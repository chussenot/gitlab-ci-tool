# frozen_string_literal: true

require 'digest'
require 'open3'
require 'tmpdir'
require_relative 'context'
require_relative 'tier2'

# Calibration of the recorded pipeline creation cases (`mode: dry_run`, ADR-0008, amendment of
# 2026-12-22): the part that needs no container. Turns a case and its context.json into the state
# a real GitLab is put in (#plan, Git repository included), and compares the creation service's
# answer with the recording. tier2_dry_run_service.rb builds the state and asks, inside the
# container; `tools/oracle/tier2 calibrate` drives both.
module Tier2DryRun
  # What lib/dry_run.rb records every case with (OracleDryRun::INSTANCE; that file loads GitLab).
  INSTANCE = { server_fqdn: 'localhost', full_path: 'gitlab-ci-tool/compat',
               sha: '0123456789abcdef0123456789abcdef01234567' }.freeze
  BLANK_SHA = '0' * 40
  UNSAID = 'a-change-the-context-does-not-name'
  ORIGINS = %w[project group instance pipeline schedule].freeze
  JOB_FIELDS = %w[stage when allow_failure failure_reason needs start_in].freeze
  NOT_GIVEN = '(not given)'
  NotBuildable = Class.new(StandardError)

  module_function

  # The state for one case, as JSON values. Raises NotBuildable with the reason, and
  # OracleContext::Refused when this reading of the context is not the recorder's: a recorded case
  # was accepted, so that is a failure, not a case to leave out.
  def plan(kase)
    files = kase.files.except(OracleContext::FILE)
    raise NotBuildable, "instance settings: #{kase.settings.keys.join(', ')}" unless kase.settings.empty?
    raise NotBuildable, 'includes from outside the repository, which the recorder fakes (external.yaml)' if kase.external
    if files.values.any? { |text| text.b.include?(INSTANCE[:full_path]) || text.b.include?(INSTANCE[:sha]) }
      raise NotBuildable, "the configuration names the recorder's own project path or commit"
    end

    context = OracleContext.new(kase.files.fetch(OracleContext::FILE), instance: INSTANCE, files: files.keys)
    repo = repository(files, context)
    names = repo[:refs].keys.group_by { |ref| ref[%r{\Arefs/(\w+)/}, 1] }
                       .transform_values { |refs| refs.map { |ref| ref.sub(%r{\Arefs/\w+/}, '') } }
    plan = {
      'entry' => kase.entry, 'default_branch' => context.default_branch, 'head' => repo[:head], 'before' => repo[:before],
      'source' => context.source, 'ref' => ref_of(context), 'inputs' => context.inputs,
      'protected_branches' => names.fetch('heads', []).select { |b| context.protected_branch?(b) },
      'protected_tags' => names.fetch('tags', []).select { |t| context.protected_tag?(t) },
      'kubernetes' => !!context.kubernetes_active,
      # Without this flag of the instance, no cluster is ever active.
      'flags' => kase.feature_flags.merge(context.kubernetes_active ? { 'certificate_based_clusters' => true } : {}),
      'variables' => ORIGINS.to_h { |origin| [origin, context.variables_of(origin)] }.merge('pipeline' => context.pipeline_variables),
      'merge_request' => context.merge_request
    }
    plan['description'] = context.project_description if context.project_description
    # Only when there are some: a plan without any keeps its digest, so its project.
    open = open_merge_requests(context)
    plan['open_merge_requests'] = open unless open.empty?
    # In the path, so that a changed case gets a new project and an unchanged one its old project.
    digest = Digest::SHA256.hexdigest(JSON.generate(plan.merge('refs' => repo[:refs])))[0, 8]
    slug = kase.name.delete_suffix('.txtar').downcase.gsub(/[^a-z0-9]+/, '-')
    plan.merge('path' => "#{slug}-#{digest}", 'bundle' => [repo[:bundle]].pack('m0'))
  end

  def ref_of(context) = context.tag ? "refs/tags/#{context.tag}" : "refs/heads/#{context.ref}"

  # The merge requests open from the pipeline's branch besides its own (CI_OPEN_MERGE_REQUESTS), the
  # oldest first. GitLab refuses two open ones with the same branches, so each gets a target branch
  # of its own.
  def open_merge_requests(context)
    (context.open_merge_requests - [context.merge_request&.fetch('iid')]).sort.map do |iid|
      { 'iid' => iid, 'source_branch' => context.ref, 'target_branch' => "calibration/open-#{iid}" }
    end
  end

  # A Git bundle whose head commit holds the case's files. The previous commit and every other ref
  # the context names are its parents, each with other content at the paths that changed since: so
  # `git diff <parent> <head>` is what the context says, and the parent is the merge base.
  def repository(files, context)
    changed = context.changed_paths
    # Not said, so the recorder refused a case that reads them: any file the case does not have. Not
    # an empty list, because a merge request without changes has no CI_MERGE_REQUEST_DIFF_ID.
    changed = [UNSAID] if changed == :unknown
    target = context.merge_request&.fetch('target_branch')
    others = context.diffs.compact.to_h { |ref, paths| [full_ref(ref == 'HEAD' ? context.default_branch : ref), paths] }
    others["refs/heads/#{target}"] = changed if target && (context.changed_paths != :unknown || !others.key?("refs/heads/#{target}"))
    others["refs/heads/#{context.default_branch}"] ||= []
    open_merge_requests(context).each { |mr| others["refs/heads/#{mr['target_branch']}"] ||= [] }
    others.delete(ref_of(context))
    before = 'refs/calibration/before' if context.source == 'push' && changed
    parents = before ? { before => changed }.merge(others) : others

    stream = +''.b
    parents.each { |ref, paths| commit(stream, ref, "Before: #{ref}", files.merge(paths.to_h { |p| [p, "old #{p}\n"] })) }
    commit(stream, ref_of(context), 'A commit', files, parents.keys)
    build(stream, context.default_branch, before)
  end

  def full_ref(ref) = ref.start_with?('refs/') ? ref : "refs/heads/#{ref}"

  # One commit in `git fast-import` syntax. Dates are fixed, so a case always has the same commits.
  def commit(stream, ref, message, files, parents = [])
    who = 'Administrator <admin@example.com> 1767225600 +0000'
    stream << "commit #{ref}\nauthor #{who}\ncommitter #{who}\ndata #{message.bytesize}\n#{message}\n".b
    parents.each_with_index { |parent, i| stream << "#{i.zero? ? 'from' : 'merge'} #{parent}\n".b }
    stream << "deleteall\n"
    files.each { |path, text| stream << "M 100644 inline #{path}\ndata #{text.bytesize}\n".b << text.b << "\n" }
    stream << "\n"
  end

  def build(stream, default_branch, before)
    Dir.mktmpdir do |dir|
      git = lambda do |*args, input: ''|
        out, err, status = Open3.capture3('git', "--git-dir=#{dir}/repo", *args, stdin_data: input, binmode: true)
        raise "git #{args.first}: #{err}" unless status.success?

        out
      end
      git.call('init', '-q', '--bare', '--object-format=sha1')
      git.call('fast-import', '--quiet', input: stream)
      git.call('symbolic-ref', 'HEAD', "refs/heads/#{default_branch}")
      head = stream.scan(/^commit (refs\S+)$/).last.first
      sha = ->(ref) { git.call('rev-parse', "#{ref}^{commit}").strip }
      result = { head: sha.call(head), before: before && sha.call(before) }
      git.call('update-ref', '-d', before) if before
      git.call('bundle', 'create', '-q', "#{dir}/bundle", 'HEAD', '--all')
      refs = git.call('for-each-ref', '--format=%(refname) %(objectname)').lines.to_h { |l| l.split.map { |s| s.force_encoding('UTF-8') } }
      result.merge(refs: refs, bundle: File.binread("#{dir}/bundle"))
    end
  end

  # The service's answer to a case where it raised (`failed`): the outcome `crash` when the recording
  # has the same error, else nil, a failure of the calibration.
  def crash(kase, failed)
    recorded = kase.recording&.fetch('pipeline', nil)
    recorded if recorded && recorded['outcome'] == 'crash' && failed.start_with?("#{recorded['errors'].first} (")
  end

  # What differs between the recording's `pipeline` and the service's answer: [] when equal. The
  # order of the jobs counts. A job's field that one side does not give is a difference, even from null.
  def compare(kase, answer)
    recorded = kase.recording&.fetch('pipeline', nil)
    return [Tier2::Diff.new(case_name: kase.name, field: 'recording', tier1: 'none', tier2: '')] unless recorded

    a, b = [recorded, answer].map { |v| Tier2.normalize_addresses(v) }.map do |v|
      # The id of the catch-all error is the request's correlation id: the recorder fixes it, a runner has none.
      v['errors'].is_a?(Array) ? v.merge('errors' => v['errors'].map { |e| e.sub(Tier2::UNDEFINED_ERROR, 'Undefined error') }) : v
    end
    diffs = %w[outcome errors].reject { |f| a[f] == b[f] }.map { |f| [f, a[f], b[f]] }
    left, right = [a, b].map { |v| v['jobs'].to_h { |j| [j['name'], j] } }
    (left.keys | right.keys).each do |n|
      next diffs << ["job #{n}", left[n], right[n]] unless left[n] && right[n]

      JOB_FIELDS.each do |f|
        l, r = [left[n], right[n]].map { |job| job.fetch(f, NOT_GIVEN) }
        diffs << ["job #{n}: #{f}", l, r] if l != r || l == NOT_GIVEN
      end
    end
    diffs << ['order of the jobs', left.keys, right.keys] if diffs.empty? && a['jobs'] != b['jobs']
    diffs.map { |field, tier1, tier2| Tier2::Diff.new(case_name: kase.name, field: field, tier1: tier1, tier2: tier2) }
  end
end
