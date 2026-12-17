# frozen_string_literal: true

require 'digest'
require 're2'

# The case's repository, served to GitLab's real include code.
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

  class Repository
    GitalyRepository = Struct.new(:storage_name, :relative_path)
    Blob = Struct.new(:id, :name, :path, :size, :data, :mode, :commit_id, keyword_init: true)

    # Gitlab::Git::Blob::MAX_DATA_DISPLAY_SIZE, the limit Repository#blobs_at passes.
    MAX_DATA_DISPLAY_SIZE = 10 * 1024 * 1024

    def initialize(files)
      @files = files # path => String (bytes)
    end

    def exists? = true
    def empty? = @files.empty?
    def root_ref = DEFAULT_BRANCH
    def root_ref_sha = SHA
    def branch_names = [DEFAULT_BRANCH]
    def branches = [OpenStruct.new(name: DEFAULT_BRANCH, target: SHA)]
    def gitaly_repository = GitalyRepository.new('default', "#{PROJECT_PATH}.git")

    def blobs_at(items, blob_size_limit: MAX_DATA_DISPLAY_SIZE)
      items.filter_map { |sha, path| blob(sha, path, blob_size_limit) }
    end

    def blob_at(sha, path, limit: MAX_DATA_DISPLAY_SIZE)
      blob(sha, path, limit)
    end

    # Top-level tree, for `rules:exists` (Context#top_level_worktree_paths).
    def tree(_sha = :head, path = nil, **)
      entries = @files.keys.select { |p| path.nil? ? !p.include?('/') : File.dirname(p) == path }
      OpenStruct.new(blobs: entries.sort.map { |p| OpenStruct.new(path: p) })
    end

    def ls_files(_ref) = @files.keys.sort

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
      return [] unless [SHA, DEFAULT_BRANCH, 'HEAD'].include?(ref)

      re = RE2::Regexp.new(filter)
      @files.keys.sort_by(&:b).select { |p| re.partial_match?(p) }
    end

    def blob(sha, path, limit)
      return unless sha == SHA

      content = @files[path]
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
    attr_reader :repository, :ci_config_path_or_default

    def initialize(files, entry)
      @repository = Repository.new(files)
      @ci_config_path_or_default = entry
    end

    def id = PROJECT_ID
    def full_path = PROJECT_PATH
    def path_with_namespace = PROJECT_PATH
    def root_namespace = nil
    def repository_storage = 'default'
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

  # Gitlab::Ci::Config builds `::Ci::Pipeline.new(project:, sha:, ...)` when none is
  # given, and asks it for predefined variables. The case's `variables` stand in for
  # what Variables::Builder#config_variables returns (project, pipeline and user
  # variables); no predefined CI_* variable exists unless the case declares it.
  class Pipeline
    attr_reader :project, :sha, :ref, :user, :source

    def self.case_variables
      Thread.current[:oracle_case_variables] || {}
    end

    def initialize(project: nil, sha: nil, ref: nil, user: nil, source: nil, **)
      @project = project
      @sha = sha
      @ref = ref
      @user = user
      @source = source
    end

    def source_ref_path = nil
    def only_workload_variables? = false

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
