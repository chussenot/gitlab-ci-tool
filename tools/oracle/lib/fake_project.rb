# frozen_string_literal: true

require 'digest'
require 're2'

# The case's repository, served to GitLab's real include code, and what lies outside it
# (other projects, remote URLs, the push's changed paths), from the case's
# `external.yaml`.
#
# The stand-in sits at `project.repository` (app/models/repository.rb, the Gitaly-backed
# model): `External::File::Local#fetch_local_content` calls `project.repository.blobs_at`
# through GitLab's own BatchLoader, and gets back blobs that answer what include code
# asks of `::Blob` (path, data, commit_id, id, size), cut at the same 10 MiB limit
# Gitaly applies. (`Gitlab::Git::Blob` itself needs the charlock_holmes native gem.)
# Everything above that call (Mapper, Verifier, File::Local, the BatchLoader batching,
# error messages, metadata) is GitLab's code.
module OracleFake
  # Fixed identity of the fake project, so include metadata (blob and raw URLs,
  # context_project, context_sha) is the same on every recording.
  PROJECT_PATH = 'gitlab-ci-tool/compat'
  PROJECT_ID = 1
  SHA = '0123456789abcdef0123456789abcdef01234567'
  DEFAULT_BRANCH = 'main'
  # The branch head before the push, when the case declares the push's changed paths.
  BEFORE_SHA = 'fedcba9876543210fedcba9876543210fedcba98'

  Unmodelled = Class.new(NotImplementedError)

  class Repository
    GitalyRepository = Struct.new(:storage_name, :relative_path)
    Blob = Struct.new(:id, :name, :path, :size, :data, :mode, :commit_id, keyword_init: true)

    # Gitlab::Git::Blob::MAX_DATA_DISPLAY_SIZE, the limit Repository#blobs_at passes.
    MAX_DATA_DISPLAY_SIZE = 10 * 1024 * 1024

    Commit = Struct.new(:id) { alias_method :sha, :id }
    ChangedPath = Struct.new(:path)

    # commits: sha => {path => bytes}; refs: branch or tag name => sha; changes: the
    # paths the push from BEFORE_SHA to SHA changed, nil when the case declares none;
    # diffs: commit sha => the paths changed between it and SHA.
    def initialize(commits, refs:, default_branch:, full_path:, changes: nil, diffs: {})
      @commits = commits
      @refs = refs
      @default_branch = default_branch
      @full_path = full_path
      @changes = changes
      @diffs = diffs
    end

    def exists? = true
    def empty? = files_at(:head).empty?
    def root_ref = @default_branch
    def root_ref_sha = @refs[@default_branch]
    def branch_names = [@default_branch]
    def branches = [OpenStruct.new(name: @default_branch, target: root_ref_sha)]
    def gitaly_repository = GitalyRepository.new('default', "#{@full_path}.git")
    def blank_ref = Gitlab::Git::SHA1_BLANK_SHA

    # Repository#commit: GitLab's own check before the RPC (Gitlab::Git::Commit.valid?),
    # then Gitaly's FindCommit as a lookup of the declared refs and commits.
    def commit(ref = nil)
      ref ||= root_ref
      return unless Gitlab::Git::Commit.valid?(ref)

      sha = resolve(ref)
      Commit.new(sha) if sha
    end

    # Gitaly FindChangedPaths for the one push the case can declare.
    def find_changed_paths(trees, merge_commit_diff_mode:)
      pairs = trees.map { |t| [t.left_tree_id, t.right_tree_id] }
      unless @changes && pairs == [[BEFORE_SHA, root_ref_sha]] && merge_commit_diff_mode == :all_parents
        raise Unmodelled, "oracle: changed paths of #{pairs.inspect} are not declared"
      end

      @changes.map { |p| ChangedPath.new(p) }
    end

    # Gitaly FindMergeBase: a `compare_to` ref the case declares is an ancestor of the
    # pipeline's commit, so it is the merge base.
    def merge_base(from, to)
      return from if to == root_ref_sha && (from == to || @diffs.key?(from))

      raise Unmodelled, "oracle: the merge base of #{from} and #{to} is not declared"
    end

    # Repository#diff_stats: GitLab's own collection over what Gitaly's DiffStats answers. Its
    # paths are the bytes of the message; find_changed_paths and ls_files make theirs UTF-8.
    def diff_stats(left, right)
      paths = left == right ? [] : @diffs.fetch(left)
      Gitlab::Git::DiffStatsCollection.new(paths.map { |p| ChangedPath.new(p.b) })
    end

    def blobs_at(items, blob_size_limit: MAX_DATA_DISPLAY_SIZE)
      items.filter_map { |sha, path| blob(sha, path, blob_size_limit) }
    end

    def blob_at(sha, path, limit: MAX_DATA_DISPLAY_SIZE)
      blob(sha, path, limit)
    end

    # Top-level tree, for `rules:exists` (Context#top_level_worktree_paths).
    def tree(sha = :head, path = nil, **)
      entries = files_at(sha).keys.select { |p| path.nil? ? !p.include?('/') : File.dirname(p) == path }
      OpenStruct.new(blobs: entries.sort.map { |p| OpenStruct.new(path: p) })
    end

    def ls_files(ref) = files_at(ref).keys.sort

    # Repository#search_files_by_wildcard_path (app/models/repository.rb), verbatim: the
    # glob becomes an RE2 pattern. Gitaly's SearchFilesByName (query '.', with a filter)
    # then lists the commit's tree (`git ls-tree -r --full-tree`, so blobs only, in
    # git's path order, which is byte order of the full paths) and keeps the paths the
    # pattern matches, with Go's regexp, the same RE2 syntax and semantics.
    def search_files_by_wildcard_path(path, ref = 'HEAD')
      regexp_string = RE2::Regexp.escape(path)

      any_directories_or_root = '(.*?\/)?'
      any_characters = '.*?'
      any_characters_except_slash = '([^\/])*?'

      regexp_string.gsub!('\*\*\/', any_directories_or_root)
      regexp_string.gsub!('\*\*', any_characters)
      regexp_string.gsub!('\*', any_characters_except_slash)

      search_files_by_regexp("^#{regexp_string}$", ref)
    end

    private

    def search_files_by_regexp(filter, ref)
      sha = resolve(ref) or return []

      re = RE2::Regexp.new(filter)
      @commits.fetch(sha).keys.sort_by(&:b).select { |p| re.partial_match?(p) }
    end

    def files_at(ref)
      sha = ref == :head ? root_ref_sha : ref
      @commits.fetch(sha) { raise Unmodelled, "oracle: no commit #{sha.inspect} in #{@full_path}" }
    end

    # A revision as `git rev-parse` resolves it, for the forms a case can declare: a ref
    # name, HEAD, a full commit SHA. nil is "not found". shortcut: ancestry (`main~1`),
    # reflog, `refs/...` and abbreviated SHAs of a declared commit raise instead of
    # guessing; model them when a case needs one.
    def resolve(ref)
      return root_ref_sha if ref == 'HEAD'
      return @refs[ref] if @refs.key?(ref)
      return ref if @commits.key?(ref)

      base = ref[/\A[^~^@]*/]
      known = ->(name) { name == 'HEAD' || @refs.key?(name) || @commits.key?(name) }
      unmodelled =
        (ref.match?(/[~^]|@\{/) && known.call(base)) || ref == '@' ||
        (ref =~ %r{\Arefs/(?:heads|tags)/(.+)\z} && known.call(Regexp.last_match(1))) ||
        (ref.match?(/\A\h{4,39}\z/) && @commits.keys.any? { |c| c.start_with?(ref) })
      raise Unmodelled, "oracle: revision #{ref.inspect} is not modelled" if unmodelled

      nil
    end

    def blob(sha, path, limit)
      files = @commits[sha] or return

      content = files[path]
      return unless content

      Blob.new(
        id: Digest::SHA1.hexdigest("blob #{content.bytesize}\0#{content}"),
        name: File.basename(path), path: path, size: content.bytesize,
        data: blob_data(content.byteslice(0, limit)), mode: '100644', commit_id: sha
      )
    end

    # The data string GitLab's include code receives, built the way production builds
    # it, because GitLab measures it: Mapper::Verifier adds
    # ObjectSpace.memsize_of(file.content.to_s) to the ci_max_total_yaml_size_bytes
    # total. Each GetBlobs message carries a new string (google-protobuf's rb_str_new;
    # Gitaly streams 128 KiB chunks), GitalyClient::BlobsStitcher joins them,
    # Gitlab::Git::Blob#data forces the result to UTF-8, and ::Blob#data (app/models/
    # blob.rb) returns `encode(UTF_8, invalid: :replace, undef: :replace)` of it. On
    # Ruby 3.4 memsize_of that string is its slot when it is embedded (0-15 bytes: 40,
    # 16-55: 80, 56-135: 160, 136-295: 320, 296-614: 640) and 40 above that, where it
    # shares its buffer. Invalid UTF-8 is passed through unreplaced, as before
    # (charlock_holmes detection is not modelled).
    GITALY_CHUNK = 128 * 1024

    def blob_data(bytes)
      parts = (0...bytes.bytesize).step(GITALY_CHUNK).map { |i| ''.b + bytes.byteslice(i, GITALY_CHUNK) }
      data = parts.join.force_encoding(Encoding::UTF_8)
      return data unless data.valid_encoding?

      data.encode(Encoding::UTF_8, invalid: :replace, undef: :replace)
    end
  end

  class Project
    attr_reader :id, :full_path, :repository, :ci_config_path_or_default

    def initialize(repository, id: PROJECT_ID, full_path: PROJECT_PATH, entry: nil, download_code: true)
      @repository = repository
      @id = id
      @full_path = full_path
      @ci_config_path_or_default = entry
      @download_code = download_code
    end

    def path_with_namespace = full_path
    def root_namespace = nil
    def repository_storage = 'default'
    def commit(ref = nil) = repository.commit(ref)
    # Ability.allowed?(the pipeline's user, :download_code, project): the case's answer.
    def download_code? = @download_code
    # Not a CI/CD Catalog resource and no releases: the catalog_resources and releases
    # tables hold no row for it.
    def catalog_resource = nil
    def releases = NO_RELEASES
    # Project CI/CD settings at their column defaults (project_ci_cd_settings).
    def ci_skip_branch_pipelines_for_mrs? = false

    # No project or group Auto DevOps setting: the instance setting decides
    # (Project#has_auto_devops_implicitly_enabled?).
    def auto_devops_enabled? = OracleStubs.setting(:auto_devops_enabled)

    # An EE instance with no licence: every licensed feature is off (Free tier).
    def feature_available?(*) = false
    def licensed_feature_available?(*) = false
    def present? = true
    def blank? = false
  end

  NO_RELEASES = Object.new.tap { |r| r.define_singleton_method(:find_by_tag) { |_tag| nil } }

  # Everything of one case outside its repository: its own project and the others it
  # declares (looked up by full path, case-insensitively, as routes are), the remote
  # URLs it declares, and the push's changed paths. From `external.yaml`:
  #
  #   remote:                      # URL => the response: status (200), body (''; !!binary
  #                                # for bytes that are not UTF-8), content_type (none)
  #     https://example.com/ci.yml: {status: 200, body: "job: ..."}
  #   projects:                    # full path => another project
  #     group/lib:
  #       default_branch: main     # what HEAD is (main)
  #       download_code: true      # whether the pipeline's user may read its code (true)
  #       refs: {main: <sha>}      # branch or tag => full commit SHA
  #       commits: {<sha>: {path: content}}
  #   changes: [path, ...]         # the push changed these (a branch update from
  #                                # BEFORE_SHA); absent: a new branch, no diff
  #   compare_to: {ref: [path]}    # another branch of the case's repository => the paths
  #                                # changed between it and the pipeline's commit
  class World
    KEYS = %w[remote projects changes compare_to].freeze
    PROJECT_KEYS = %w[default_branch download_code refs commits].freeze
    REMOTE_KEYS = %w[status body content_type].freeze

    Invalid = Class.new(StandardError)

    attr_reader :project, :changes

    def self.current = Thread.current[:oracle_world]

    # project: that of a dry_run case, whose context.json says what changed.
    def initialize(files, entry, doc, project: nil)
      doc ||= {}
      check_keys('external.yaml', doc, project ? KEYS - %w[changes compare_to] : KEYS)
      @changes = doc['changes']&.then { |c| list_of_strings('changes', c) }
      refs = { DEFAULT_BRANCH => SHA }
      diffs = mapping('compare_to', doc['compare_to']).to_h do |ref, paths|
        raise Invalid, "compare_to: #{ref} is the pipeline's own branch" if ref == DEFAULT_BRANCH

        [refs[ref] = Digest::SHA1.hexdigest(ref), list_of_strings("compare_to: #{ref}", paths)]
      end
      @project = project || Project.new(
        Repository.new({ SHA => files }, refs: refs, default_branch: DEFAULT_BRANCH,
          full_path: PROJECT_PATH, changes: @changes, diffs: diffs),
        entry: entry
      )
      @projects = { PROJECT_PATH => @project }
      mapping('projects', doc['projects']).each { |path, spec| add_project(path, spec) }
      @remote = mapping('remote', doc['remote']).to_h { |url, spec| [url, remote_response(url, spec)] }
    end

    def projects_by_full_path(paths) = paths.filter_map { |p| @projects[p.to_s.downcase] }.uniq
    def find_project(path) = @projects[path.to_s.downcase]

    def remote(url)
      @remote.fetch(url) { raise Unmodelled, "oracle: remote URL #{url} is not declared in external.yaml" }
    end

    private

    def add_project(path, spec)
      check_keys("projects: #{path}", spec, PROJECT_KEYS)
      commits = mapping("projects: #{path}: commits", spec['commits']).to_h do |sha, files|
        raise Invalid, "projects: #{path}: #{sha.inspect} is not a full commit SHA" unless sha.match?(/\A\h{40}\z/)

        [sha, mapping("projects: #{path}: commits: #{sha}", files).transform_values { |v| string(path, v) }]
      end
      refs = mapping("projects: #{path}: refs", spec['refs']).transform_values do |sha|
        raise Invalid, "projects: #{path}: refs: #{sha.inspect} is not one of its commits" unless commits.key?(sha)

        sha
      end
      branch = spec.fetch('default_branch', DEFAULT_BRANCH)
      raise Invalid, "projects: #{path}: default_branch #{branch.inspect} is not in refs" unless refs.key?(branch)
      raise Invalid, "projects: #{path} is declared twice" if @projects.key?(path.downcase)

      repo = Repository.new(commits, refs: refs, default_branch: branch, full_path: path)
      @projects[path.downcase] = Project.new(repo, id: @projects.size + 1, full_path: path,
        download_code: spec.fetch('download_code', true) == true)
    end

    def remote_response(url, spec)
      check_keys("remote: #{url}", spec, REMOTE_KEYS)
      status = spec.fetch('status', 200)
      raise Invalid, "remote: #{url}: status must be an integer" unless status.is_a?(Integer)

      type = spec['content_type']
      raise Invalid, "remote: #{url}: content_type must be a string" unless type.nil? || type.is_a?(String)

      # HTTParty::Request#handle_response: Net::HTTP's body is binary, and TextEncoder
      # labels it with the charset of the Content-Type header, converting nothing.
      body = string(url, spec.fetch('body', '')).b
      Response.new(status, HTTParty::TextEncoder.new(body, content_type: type).call)
    end

    def check_keys(where, hash, allowed)
      raise Invalid, "#{where} must be a mapping" unless hash.is_a?(Hash)

      unknown = hash.keys - allowed
      raise Invalid, "#{where}: unknown keys #{unknown.join(', ')}" unless unknown.empty?
    end

    # A mapping with string keys (a quoted SHA: YAML reads 0123... as an octal integer).
    def mapping(where, value)
      return {} if value.nil?
      raise Invalid, "#{where} must be a mapping" unless value.is_a?(Hash)
      raise Invalid, "#{where}: quote the keys" unless value.keys.all?(String)

      value
    end

    def list_of_strings(where, value)
      raise Invalid, "#{where} must be a list of strings" unless value.is_a?(Array) && value.all?(String)

      value
    end

    def string(where, value)
      raise Invalid, "#{where}: content must be a string" unless value.is_a?(String)

      value.dup.force_encoding(Encoding::UTF_8)
    end
  end

  # A remote server's answer, as the HTTParty::Response that gitlab-http returns:
  # `nil?` is HTTParty 0.24's (an empty body reads as no response).
  Response = Struct.new(:code, :body) do
    def nil? = body.nil? || body.empty?
  end

  # The LazyResponse of Gitlab::HTTP.get(url, async: true, ...) (gems/gitlab-http): the
  # response the case declares for the URL. shortcut: what the gem decides from the DNS
  # answer on is not modelled (UrlBlocker's refusal of local or unresolvable hosts,
  # redirects, the max_bytes limit): a declared URL stands for a host that resolves to a
  # public address, and a redirect or a body over max_bytes cannot be recorded.
  class RemoteRequest
    # The ArgumentError of an https URL with no path to request (`https:x.yml`), named so
    # that the runner tells it from an ArgumentError of the oracle's own.
    RequestError = Class.new(ArgumentError)

    def initialize(url, options)
      @url = url
      @max_bytes = options.fetch(:max_bytes, 0)
    end

    def execute = self
    def wait = self
    def complete? = true

    # NewConnectionAdapter#connection up to the DNS lookup: UrlBlocker's own checks of the
    # URL, in validate_url_with_proxy!'s order, then out of HTTParty before any connection.
    CONNECTION_ADAPTER = lambda do |uri, _options|
      blocker = Gitlab::HTTP_V2::UrlBlocker
      url = blocker.send(:parse_url, uri)
      blocker.send(:validate_uri, uri: url, schemes: %w[http https], ports: [], enforce_sanitization: false,
        enforce_user: false, ascii_only: false)
      blocker.send(:validate_cloud_metadata_hostname!, url)
      throw :connect
    rescue Gitlab::HTTP_V2::UrlBlocker::BlockedUrlError => e
      raise Gitlab::HTTP::BlockedUrlError, "URL is blocked: #{e.message}"
    end

    # HTTParty reads the URL inside the promise, before any connection, and LazyResponse
    # raises here what it raised: a URL it cannot parse, a scheme it does not support, no
    # path to request (`https:x.yml`), a URL the blocker refuses.
    def value
      reach_connection
      response = World.current.remote(@url)
      raise Unmodelled, "oracle: a redirect from #{@url} is not modelled" if (300..399).cover?(response.code)
      if @max_bytes.positive? && response.body.bytesize > @max_bytes
        raise Unmodelled, "oracle: a body over max_bytes from #{@url} is not modelled"
      end

      response
    end

    private

    def reach_connection
      catch(:connect) { HTTParty::Request.new(Net::HTTP::Get, @url, connection_adapter: CONNECTION_ADAPTER).perform }
    rescue ArgumentError => e
      raise RequestError, e.message
    end
  end

  # Gitlab::Ci::Config builds `::Ci::Pipeline.new(project:, sha:, ...)` when none is
  # given, and asks it for predefined variables. The case's `variables` stand in for
  # what Variables::Builder#config_variables returns (project, pipeline and user
  # variables); no predefined CI_* variable exists unless the case declares it.
  class Pipeline
    include Gitlab::Utils::StrongMemoize

    attr_reader :project, :sha, :ref, :user, :source

    def self.case_variables
      Thread.current[:oracle_case_variables] || {}
    end

    def initialize(project: nil, sha: nil, ref: nil, user: nil, source: nil, before_sha: nil, **)
      @project = project
      @sha = sha
      @ref = ref
      @user = user
      @source = source
      @before_sha = before_sha
    end

    def project_id = project&.id
    def source_ref_path = nil
    def only_workload_variables? = false

    # Ci::Pipeline#before_sha, and #git_ref (Ci::HasRef) of a branch pipeline.
    def before_sha = @before_sha || project.repository.blank_ref
    def git_ref = Gitlab::Git::BRANCH_REF_PREFIX + ref.to_s

    # Ci::Pipeline#changed_paths, for a push pipeline: no merge request, no external
    # pull request.
    def changed_paths
      strong_memoize(:changed_paths) do
        push_details.changed_paths if push_details.branch_updated?
      end
    end

    def push_details
      strong_memoize(:push_details) { Gitlab::Git::Push.new(project, before_sha, sha, git_ref) }
    end

    # Ci::Pipeline#modified_paths_since, for rules:changes:compare_to.
    def modified_paths_since(compare_to_sha)
      strong_memoize_with(:modified_paths_since, compare_to_sha) do
        project.repository.diff_stats(project.repository.merge_base(compare_to_sha, sha), sha).paths
      end
    end

    def variables_builder
      vars = self.class.case_variables
      Struct.new(:vars) do
        def config_variables
          Gitlab::Ci::Variables::Collection.new(vars.map { |k, v| { key: k.to_s, value: v.to_s } })
        end
      end.new(vars)
    end
  end
end

Ci.const_set(:Pipeline, OracleFake::Pipeline) unless Ci.const_defined?(:Pipeline, false)
