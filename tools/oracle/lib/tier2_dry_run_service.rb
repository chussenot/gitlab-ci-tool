# frozen_string_literal: true

# Runs inside the GitLab container, in one `gitlab-rails runner`: builds the state of each plan
# (tier2_dry_run.rb) in its own project of the group GROUP, then asks Ci::CreatePipelineService with
# dry_run for its pipeline. `tools/oracle/tier2 calibrate` puts GROUP and PLANS_BASE64 before this file.
#
# Every step finds what an earlier run made or makes it, so a second run reuses the state. After
# a change to this file, remove the group first (docs/how-to/record-compatibility-fixtures.md).
# Nothing outside the group changes: the questions are asked in a read-only database session, and
# instance variables and feature flags are given to this process only (InProcess).
require 'base64'
require 'json'

module InProcess
  mattr_accessor :flags, :instance_rows, default: {}

  module Flags
    def enabled?(key, *, **) = InProcess.flags.fetch(key.to_s) { super }
  end

  module InstanceVariables
    # GitLab's own split of the rows (Ci::InstanceVariable.cached_data).
    def cached_data = { all: InProcess.instance_rows, unprotected: InProcess.instance_rows.reject(&:protected?) }
  end
end
Feature.singleton_class.prepend(InProcess::Flags)
Ci::InstanceVariable.singleton_class.prepend(InProcess::InstanceVariables)

class State
  def initialize(user, root)
    @user = user
    @root = root
  end

  def self.group(user, path, parent = nil)
    found = Group.find_by_full_path([parent&.full_path, path].compact.join('/')) and return found
    params = { name: path, path: path, parent_id: parent&.id, visibility_level: Gitlab::VisibilityLevel::PRIVATE,
               organization_id: user.organization_id }
    group = Groups::CreateService.new(user, params).execute.payload[:group]
    group.persisted? ? group : raise("group #{path}: #{group.errors.full_messages.join(', ')}")
  end

  def self.columns(row)
    { key: row['key'], value: row['value'], raw: !!row['raw'], variable_type: row['file'] ? 'file' : 'env_var' }
  end

  def self.owned(row) = columns(row).merge(protected: !!row['protected'], masked: !!row['masked'])

  # Returns the project's id and what the question needs.
  def build(plan)
    # A group variable gets a group of its own, else every case would see it.
    parent = plan['variables']['group'].empty? ? @root : State.group(@user, plan['path'], @root)
    project = Project.find_by_full_path("#{parent.full_path}/#{plan['path']}") || create_project(plan, parent)
    restore_repository(project, plan)
    protect(project, plan)
    variables(parent, plan['variables']['group'])
    variables(project, plan['variables']['project'])
    cluster(project) if plan['kubernetes']
    # Even a dry run makes this row when it is missing (Chain::Seed), which a read-only session refuses.
    Ci::Ref.find_or_create_by!(project_id: project.id, ref_path: plan['ref'])
    # In the order of their numbers, as a project creates them: GitLab names the latest row first.
    [*plan['open_merge_requests'], plan['merge_request']].compact.sort_by { |facts| facts['iid'] }.each { |facts| merge_request(project, facts) }
    { project: project.id, schedule: (schedule(project, plan).id if plan['source'] == 'schedule'),
      trigger: (trigger(project).id if plan['source'] == 'trigger'),
      merge_request: (merge_request(project, plan['merge_request']).id if plan['merge_request']) }
  end

  private

  def create_project(plan, parent)
    # No Pages: the recorder's project has none, and the instance's domain is not a case's fact.
    params = { name: plan['path'], path: plan['path'], namespace_id: parent.id, visibility_level: Gitlab::VisibilityLevel::PRIVATE,
               skip_repository: true, skip_wiki: true, pages_access_level: 'disabled' }
    params[:description] = plan['description'] if plan['description']
    params[:ci_config_path] = plan['entry'] unless plan['entry'] == '.gitlab-ci.yml'
    project = Projects::CreateService.new(@user, params).execute
    raise "project #{plan['path']}: #{project.errors.full_messages.join(', ')}" unless project.persisted?

    # A new project lets nobody set pipeline variables unless told otherwise.
    project.ci_cd_settings.update!(pipeline_variables_minimum_override_role: :developer)
    project
  end

  # From a bundle, as an import does: no push, so no pipeline, no detected language, no event.
  def restore_repository(project, plan)
    unless project.repository_exists?
      Tempfile.create('calibration') do |file|
        file.binmode
        file.write(Base64.strict_decode64(plan['bundle']))
        file.close
        project.repository.create_from_bundle(file.path)
      end
      project.repository.expire_all_method_caches
      project.repository.after_create
    end
    project.repository.expire_all_method_caches
    got = [project.commit(plan['ref'])&.sha, project.default_branch]
    raise "repository: #{got} instead of #{plan.values_at('head', 'default_branch')}" unless got == plan.values_at('head', 'default_branch')
  end

  def protect(project, plan)
    levels = [{ access_level: Gitlab::Access::MAINTAINER }]
    (project.protected_branches.map(&:name) - plan['protected_branches']).each do |name|
      ProtectedBranches::DestroyService.new(project, @user).execute(project.protected_branches.find_by!(name: name))
    end
    (plan['protected_branches'] - project.protected_branches.reload.map(&:name)).each do |name|
      params = { name: name, push_access_levels_attributes: levels, merge_access_levels_attributes: levels }
      ProtectedBranches::CreateService.new(project, @user, params).execute(skip_rate_limit: true).then { |b| b.persisted? || raise("protected branch #{name}: #{b.errors.full_messages}") }
    end
    (plan['protected_tags'] - project.protected_tags.map(&:name)).each do |name|
      ProtectedTags::CreateService.new(project, @user, { name: name, create_access_levels_attributes: levels }).execute
        .then { |t| t.persisted? || raise("protected tag #{name}: #{t.errors.full_messages}") }
    end
  end

  def variables(owner, rows)
    rows.each do |row|
      scope = row['environment_scope'] || '*'
      owner.variables.find_by(key: row['key'], environment_scope: scope) ||
        owner.variables.create!(State.owned(row).merge(environment_scope: scope))
    end
  end

  # Never contacted: GitLab reads only that the project has an enabled one.
  def cluster(project)
    return if project.clusters.any?

    Clusters::Cluster.create!(name: 'calibration', user: @user, projects: [project], cluster_type: :project_type, enabled: true, managed: false,
      provider_type: :user, platform_type: :kubernetes, organization_id: project.organization_id,
      platform_kubernetes_attributes: { api_url: 'https://192.0.2.1', token: 'none' })
  end

  def schedule(project, plan)
    project.pipeline_schedules.first || project.pipeline_schedules.create!(owner: @user, description: 'A schedule', ref: plan['ref'],
      cron: '0 0 1 1 *', cron_timezone: 'UTC', active: false, variables_attributes: plan['variables']['schedule'].map { |row| State.columns(row) })
  end

  def trigger(project) = project.triggers.first || project.triggers.create!(owner: @user, description: 'A trigger')

  def merge_request(project, facts)
    found = project.merge_requests.find_by(iid: facts['iid']) and return found
    labels = (facts['labels'] || []).map { |title| project.labels.find_or_create_by!(title: title) { |l| l.color = '#112233' } }
    # The recorder's title for a case that gives none (OracleDryRun::MergeRequest).
    title = facts['title'] || (facts['draft'] ? 'Draft: A change' : 'A change')
    # The model, not its service: the service would start a pipeline.
    MergeRequest.create!(iid: facts['iid'], author: @user, title: title, labels: labels, source_project: project, target_project: project,
      source_branch: facts['source_branch'], target_branch: facts['target_branch'])
  end
end

# What a recording holds of a job. A field the model does not give is left out, never written as
# null: the comparison names it (Tier2DryRun.compare).
def job_answer(stage, job)
  # A job that did not fail reads `unknown_failure`, the enum's zero.
  answer = { name: job.name, stage: stage.name, when: job.when, allow_failure: !!job.allow_failure, failure_reason: (job.failure_reason if job.failed?) }
  needs = job.needs.map { |need| { name: need.name, artifacts: need.artifacts, optional: need.optional } }
  # As OracleDryRun.needs: null is a job ordered by its stage, [] one that waits for nothing.
  none = { 'stage' => nil, 'dag' => [] }
  if needs.any? then answer[:needs] = needs
  elsif none.key?(job.scheduling_type) then answer[:needs] = none[job.scheduling_type]
  end
  # The definition the seed gave the job; Ci::Metadatable#options would answer {} without one.
  options = job.temp_job_definition&.config&.dig(:options)
  answer[:start_in] = options[:start_in] if options
  answer
end

def ask(user, plan, ids)
  InProcess.flags = plan['flags']
  InProcess.instance_rows = plan['variables']['instance'].map { |row| Ci::InstanceVariable.new(State.owned(row)).tap(&:readonly!) }
  project = Project.find(ids[:project])
  mr = project.merge_requests.find(ids[:merge_request]) if ids[:merge_request]
  params = { ref: mr ? mr.ref_path : plan['ref'], variables_attributes: plan['variables']['pipeline'].map { |row| State.columns(row) } }
  params.merge!(before: plan['before'] || Gitlab::Git::SHA1_BLANK_SHA, after: plan['head'], checkout_sha: plan['head']) if plan['source'] == 'push'
  options = { schedule: (project.pipeline_schedules.find(ids[:schedule]) if ids[:schedule]),
              trigger: (project.triggers.find(ids[:trigger]) if ids[:trigger]), merge_request: mr }
  pipeline = Ci::CreatePipelineService.new(project, user, params)
    .execute(plan['source'].to_sym, ignore_skip_ci: true, dry_run: true, inputs: plan['inputs'], **options).payload
  outcome = pipeline.failure_reason.presence || 'created'
  jobs = (outcome == 'created' ? pipeline.stages : []).flat_map do |stage|
    stage.statuses.map { |job| job_answer(stage, job) }
  end
  { outcome: outcome, errors: pipeline.error_messages.map(&:content), jobs: jobs }
ensure
  InProcess.flags = {}
  InProcess.instance_rows = []
end

def each_plan(plans, answers)
  plans.each do |name, plan|
    next if answers.key?(name)

    Gitlab::SafeRequestStore.ensure_request_store { yield name, plan }
  rescue StandardError => e
    where = e.backtrace.grep(%r{/gitlab-rails/(app|lib/gitlab/ci|ee)/}).first(5).map { |l| l[%r{gitlab-rails/(.*)}, 1] }
    answers[name] = { failed: "#{e.class}: #{e.message.squish} (#{where.join(', ')})" }
  end
end

def read_only!
  [ApplicationRecord, Ci::ApplicationRecord].each do |record|
    record.connection.execute('SET default_transaction_read_only = on')
    raise 'the session is not read-only' unless record.connection.select_value('SHOW default_transaction_read_only') == 'on'
  end
end

user = User.find_by_username('root')
plans = JSON.parse(Base64.decode64(PLANS_BASE64))
answers = {}
ids = {}
state = State.new(user, State.group(user, GROUP))
each_plan(plans, answers) { |name, plan| ids[name] = state.build(plan) }
read_only!
each_plan(plans, answers) { |name, plan| answers[name] = ask(user, plan, ids.fetch(name)) }
puts "RESULT #{Base64.strict_encode64(JSON.generate(answers))}"
