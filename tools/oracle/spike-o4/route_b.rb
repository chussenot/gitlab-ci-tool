#!/usr/bin/env ruby
# frozen_string_literal: true

# Spike gct-djd, route B: the same cases on a real GitLab EE instance (the tier-2 container).
#
#   GITLAB_TOKEN_FILE=<file> STATE_DIR=<directory> ruby route_b.rb [<name filter>]  > results-b.json
#
# Builds each context as real state in its own project of the group gctdjd-o4 (created if
# missing, reused otherwise; what it created is noted in STATE_DIR), then asks three ways:
#
#   lint     POST /projects/:id/ci/lint, dry_run: the public API. Source push, a ref, nothing
#            else: asked for every push context, also where it cannot say `changes`
#   real     the pipeline GitLab created for the push, tag, schedule, trigger, API call, web
#            form (GraphQL) or merge request
#   service  the service behind both, Ci::CreatePipelineService with dry_run, called in
#            `gitlab-rails runner` with the context's real records. The database session is
#            read-only (PGOPTIONS), so a write would fail instead of happening
#
# Standard library only.

require 'base64'
require 'json'
require 'net/http'
require 'open3'
require 'yaml'

GROUP = 'gctdjd-o4'
CONTAINER = 'gct-tier2'
TOKEN = File.read(ENV.fetch('GITLAB_TOKEN_FILE')).strip
BLANK = '0' * 40
$stdout.sync = $stderr.sync = true

TIMES = Hash.new { |h, k| h[k] = [] }
def timed(what)
  started = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  yield
ensure
  TIMES[what] << (Process.clock_gettime(Process::CLOCK_MONOTONIC) - started)
end

# [status, body]; waits for a busy or restarting instance (502, 503, a refused connection).
def api(verb, path, base: '/api/v4', **body)
  tries = 0
  begin
    req = Net::HTTP.const_get(verb.to_s.capitalize).new(base + path, 'Content-Type' => 'application/json', 'PRIVATE-TOKEN' => TOKEN)
    req.body = JSON.generate(body) unless body.empty?
    res = Net::HTTP.start('127.0.0.1', 8929, read_timeout: 300) { |h| h.request(req) }
    raise IOError, "HTTP #{res.code}" if %w[502 503].include?(res.code)

    [res.code.to_i, (JSON.parse(res.body) if res.body && !res.body.empty?)]
  rescue SystemCallError, IOError, Net::ReadTimeout, JSON::ParserError => e
    raise "#{verb} #{path}: #{e.message}" if (tries += 1) > 20

    sleep 10
    retry
  end
end

def api!(verb, path, **)
  status, answer = api(verb, path, **)
  raise "#{verb} #{path}: #{status} #{JSON.generate(answer)[0, 300]}" unless (200..299).cover?(status)

  answer
end

# --- real state ---------------------------------------------------------------------------

def group_id
  status, group = api(:get, "/groups/#{GROUP}")
  status == 200 ? group['id'] : api!(:post, '/groups', name: GROUP, path: GROUP, visibility: 'private')['id']
end

def set_variables(owner, wanted)
  have = api!(:get, "#{owner}/variables?per_page=100").map { |v| v['key'] }
  (wanted || {}).except(*have).each { |k, v| api!(:post, "#{owner}/variables", key: k, value: v, protected: false, raw: true) }
end

def commit(pid, branch, files, **more)
  actions = files.map { |path, text| { action: more[:start_branch] || more[:update] ? 'update' : 'create', file_path: path, content: text } }
  more.delete(:update)
  timed('commit') { api!(:post, "/projects/#{pid}/repository/commits", branch: branch, commit_message: 'A commit', actions: actions, **more) }['id']
end

# Creates the project, its files and every context; returns what the queries need.
def build(kase, gid)
  path = "gctdjd-#{kase['name']}"
  status, project = api(:get, "/projects/#{GROUP}%2F#{path}")
  fresh = status == 404
  project = timed('project') { api!(:post, '/projects', name: path, path: path, namespace_id: gid, visibility: 'private') } if fresh
  pid = project['id']
  state = { 'project_id' => pid, 'contexts' => {} }
  unless fresh
    raise "#{GROUP}/#{path} exists but #{state_file(kase)} does not: use the STATE_DIR of its run, or delete the project" unless File.exist?(state_file(kase))

    return JSON.parse(File.read(state_file(kase)))
  end

  # A new project lets nobody set pipeline variables unless told otherwise.
  api!(:put, "/projects/#{pid}", ci_pipeline_variables_minimum_override_role: 'developer')
  set_variables("/projects/#{pid}", kase['variables'])
  touched = kase['contexts'].values.compact.flat_map { |c| (c['changes'] || []) + (c.dig('compare_to', 'main') || []) }.uniq
  # Every path a context changes exists from the start, so that a change is an update.
  files = { '.gitlab-ci.yml' => kase['config'], 'README.md' => "# spike\n" }.merge(touched.to_h { |p| [p, "one\n"] }, kase['files'] || {})
  base = commit(pid, 'main', files)

  kase['contexts'].each do |name, ctx|
    ctx ||= {}
    source = ctx.fetch('source', 'push')
    ref = ctx.fetch('ref', 'main')
    vars = (ctx['variables'] || {}).map { |k, v| { key: k, value: v } }
    seen = { 'source' => source, 'ref' => ref, 'tag' => ctx['tag'], 'variables' => ctx['variables'] }
    case source
    when 'push'
      if ctx['tag']
        api!(:post, "/projects/#{pid}/repository/tags", tag_name: ref, ref: base)
        seen.merge!('sha' => base, 'before' => BLANK)
      elsif ref != 'main'
        paths = ctx.dig('compare_to', 'main') || ['README.md']
        seen.merge!('sha' => commit(pid, ref, paths.to_h { |p| [p, "two\n"] }, start_branch: 'main'), 'before' => BLANK)
      elsif ctx['changes']
        seen.merge!('sha' => commit(pid, 'main', ctx['changes'].to_h { |p| [p, "three\n"] }, update: true), 'before' => base)
      else
        seen.merge!('sha' => base, 'before' => BLANK)
      end
    when 'schedule'
      s = api!(:post, "/projects/#{pid}/pipeline_schedules", description: 'A schedule', ref: 'refs/heads/main', cron: '0 0 1 1 *', active: false)
      vars.each { |v| api!(:post, "/projects/#{pid}/pipeline_schedules/#{s['id']}/variables", **v) }
      api!(:post, "/projects/#{pid}/pipeline_schedules/#{s['id']}/play")
      seen['schedule_id'] = s['id']
    when 'trigger'
      t = api!(:post, "/projects/#{pid}/triggers", description: 'A trigger')
      seen['answer'] = timed('create pipeline') { api(:post, "/projects/#{pid}/trigger/pipeline", token: t['token'], ref: ref, variables: ctx['variables'] || {}) }.last
      seen['trigger_id'] = t['id']
    when 'api'
      seen['answer'] = timed('create pipeline') { api(:post, "/projects/#{pid}/pipeline", ref: ref, variables: vars) }.last
    when 'web'
      # The mutation says `web` when the operation has the web page's own name.
      query = 'mutation internalPipelineCreate($i: PipelineCreateInput!) { pipelineCreate(input: $i) { errors pipeline { iid } } }'
      input = { projectPath: "#{GROUP}/#{path}", ref: ref, variables: vars }
      seen['answer'] = timed('create pipeline') { api!(:post, '/graphql', base: '/api', query: query, operationName: 'internalPipelineCreate', variables: { i: input }) }
    when 'merge_request_event'
      unless api(:get, "/projects/#{pid}/repository/branches/#{ref}").first == 200
        commit(pid, ref, (ctx['changes'] || ['README.md']).to_h { |p| [p, "two\n"] }, start_branch: 'main')
      end
      mr = ctx['merge_request'] || {}
      seen['mr_iid'] = api!(:post, "/projects/#{pid}/merge_requests", source_branch: ref, target_branch: 'main',
        title: mr['title'] || 'Feature', labels: (mr['labels'] || []).join(','))['iid']
    end
    seen.delete('answer') unless seen['answer'].is_a?(Hash) && (seen['answer']['message'] || seen['answer']['errors'])
    state['contexts'][name] = seen
  end
  File.write(state_file(kase), JSON.pretty_generate(state))
  state
end

def state_file(kase) = File.join(ENV.fetch('STATE_DIR'), "#{kase['name']}.json")

# Pushes, schedules and merge requests create their pipeline in sidekiq.
# shortcut: an empty queue, not a finished job (one thread is always busy); a pipeline that
# comes later reads as `no pipeline`, and a second run (the state is reused) finds it.
def wait_for_sidekiq
  idle = 0
  until idle == 6
    backlog = api!(:get, '/sidekiq/queue_metrics')['queues'].values.sum { |q| q['backlog'] }
    backlog.zero? ? idle += 1 : idle = 0
    sleep 5
  end
end

# --- the three questions --------------------------------------------------------------------

def lint(state, kase, ctx)
  ref = ctx['ref']
  body = timed('lint') { api!(:post, "/projects/#{state['project_id']}/ci/lint", content: kase['config'], dry_run: true, include_jobs: true, ref: ref) }
  errors = body['errors']
  outcome = if errors.empty? then 'created'
            elsif errors.first.include?('workflow:rules') then 'filtered_by_workflow_rules'
            elsif errors.first.include?('would have been empty') then 'filtered_by_rules'
            else 'config_error'
            end
  { 'outcome' => outcome, 'errors' => errors,
    'jobs' => (body['jobs'] || []).map { |j| j.slice('name', 'stage', 'when', 'allow_failure').merge('tags' => j['tag_list']) } }
end

RUNNER = <<~'RUBY'
  require 'base64'
  require 'json'
  [ApplicationRecord, Ci::ApplicationRecord].each do |r|
    abort 'the session is not read-only' unless r.connection.select_value('SHOW default_transaction_read_only') == 'on'
  end
  user = User.find_by_username('root')
  jobs = ->(pipeline) do
    pipeline.stages.sort_by(&:position).flat_map do |s|
      statuses = pipeline.persisted? ? CommitStatus.where(pipeline: pipeline, stage_id: s.id).order(:id).to_a : s.statuses
      statuses.map { |j| { name: j.name, stage: s.name, when: j.when, allow_failure: j.allow_failure, tags: (j.tag_list if j.is_a?(Ci::Build)).to_a, failure_reason: (j.failure_reason if j.failed?) } }
    end
  end
  out = {}
  JSON.parse(Base64.decode64(DATA_BASE64)).each do |id, c|
    project = Project.find(c['project_id'])
    mr = project.merge_requests.find_by_iid(c['mr_iid']) if c['mr_iid']
    schedule = project.pipeline_schedules.find(c['schedule_id']) if c['schedule_id']
    trigger = project.triggers.find(c['trigger_id']) if c['trigger_id']
    ref = mr ? mr.ref_path : "refs/#{c['tag'] ? 'tags' : 'heads'}/#{c['ref']}"
    params = { ref: ref, variables_attributes: schedule ? nil : c['variables']&.map { |k, v| { key: k, value: v } } }
    params.merge!(before: c['before'], after: c['sha'], checkout_sha: c['sha']) if c['source'] == 'push'
    started = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    Gitlab::SafeRequestStore.ensure_request_store do
      pipeline = Ci::CreatePipelineService.new(project, user, params.compact)
        .execute(c['source'].to_sym, ignore_skip_ci: true, dry_run: true, schedule: schedule, trigger: trigger, merge_request: mr).payload
      failed = pipeline.failure_reason.presence
      out[id] = { service: { outcome: failed || 'created', errors: pipeline.error_messages.map(&:content), jobs: failed ? [] : jobs.call(pipeline) } }
    end
    out[id][:ms] = ((Process.clock_gettime(Process::CLOCK_MONOTONIC) - started) * 1000).round
    next if %w[pipeline webide].include?(c['source']) # no event was made for these

    # What GitLab created for the same event: the newest pipeline of that source and ref (and commit, for a push).
    found = Ci::Pipeline.where(project_id: project.id, source: c['source'], ref: mr ? mr.ref_path : c['ref'])
    found = found.where(sha: c['sha']) if c['sha']
    real = found.order(:id).last
    out[id][:real] = real ? { outcome: real.failure_reason || 'created', errors: real.error_messages.map(&:content), jobs: jobs.call(real) } : { outcome: 'no pipeline', errors: [], jobs: [] }
  rescue StandardError => e
    (out[id] ||= {})[:service] ||= { outcome: 'route-b-failed', errors: ["#{e.class}: #{e.message}"], jobs: [] }
  end
  puts "RESULT #{Base64.strict_encode64(JSON.generate(out))}"
RUBY

def rails(contexts)
  script = "DATA_BASE64 = '#{Base64.strict_encode64(JSON.generate(contexts))}'\n#{RUNNER}"
  out, err, status = timed('rails runner, whole run') do
    Open3.capture3('docker', 'exec', '-i', '-e', 'PGOPTIONS=-c default_transaction_read_only=on', CONTAINER,
      'gitlab-rails', 'runner', '-', stdin_data: script)
  end
  line = out.lines.find { |l| l.start_with?('RESULT ') } or raise "rails runner (#{status.exitstatus}): #{(out + err).lines.last(8).join}"
  JSON.parse(Base64.decode64(line.delete_prefix('RESULT ')))
end

cases = YAML.safe_load_file(File.join(__dir__, 'cases.yaml'))
cases.select! { |c| c['name'].include?(ARGV.first) } if ARGV.first
gid = group_id
set_variables("/groups/#{gid}", cases.map { |c| c['group_variables'] || {} }.reduce({}, :merge))

states = cases.to_h { |c| [c['name'], build(c, gid)] }
wait_for_sidekiq
warn 'state built'
results = {}
asked = {}
cases.each do |kase|
  state = states[kase['name']]
  state['contexts'].each do |name, ctx|
    id = "#{kase['name']}/#{name}"
    asked[id] = ctx.merge('project_id' => state['project_id'])
    results[id] = ctx['source'] == 'push' ? { 'lint' => lint(state, kase, ctx) } : {}
    results[id]['create_error'] = ctx['answer'] if ctx['answer']
  end
end
warn 'linted'
rails(asked).each { |id, answer| results[id].merge!(answer) }
TIMES['service dry run'] = results.values.filter_map { |r| r.delete('ms')&./(1000.0) }
TIMES.each { |what, s| warn format('%-26s n=%-3d median %.2fs  max %.2fs', what, s.size, s.sort[s.size / 2], s.max) }
puts JSON.pretty_generate(results)
