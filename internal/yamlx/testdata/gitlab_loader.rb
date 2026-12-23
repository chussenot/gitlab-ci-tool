# Loads GitLab's real YAML loader (MultiDocYaml, Loader::Yaml, Ci::Config::Yaml::Loader
# and Result) from a checkout at the pinned commit, with the smallest stubs for the
# Rails pieces it touches. Used by gen_goldens.rb; not part of the product.
#
# Env: GITLAB_SRC (checkout), GEM_PATH with activesupport (the oracle bundle).
require 'yaml'
require 'json'
require 'active_support'
require 'active_support/all'
require 'fast_blank' # String#blank? is this gem's in GitLab (tools/oracle/lib/boot.rb)

GITLAB_SRC = ENV.fetch('GITLAB_SRC') { abort 'set GITLAB_SRC to the pinned gitlab checkout' }
def gl_require(rel) = require File.join(GITLAB_SRC, rel)

module Gitlab
  module EncodingHelper # lib/gitlab/encoding_helper.rb (the two methods the loader calls)
    BOM_UTF8 = "\xEF\xBB\xBF"
    module_function

    def strip_bom(message) = message.delete_prefix(BOM_UTF8)
    def valid_utf8?(message) = message.encoding == Encoding::UTF_8 && message.valid_encoding?
  end

  Settings = Struct.new(:max_yaml_size_bytes, :max_yaml_depth)
  module CurrentSettings # app/models/application_setting_implementation.rb:168-169 defaults
    def self.current_application_settings
      Settings.new(Integer(ENV.fetch('MAX_YAML_SIZE_BYTES', 2 * 1024 * 1024)), Integer(ENV.fetch('MAX_YAML_DEPTH', 100)))
    end
  end
end

gl_require 'gems/gitlab-utils/lib/gitlab/utils/strong_memoize'
module Gitlab; module Utils; module Override
  def override(_m) = nil
end; end; end
gl_require 'gems/gitlab-utils/lib/gitlab/utils/deep_size'
gl_require 'lib/gitlab/config/loader/format_error'
gl_require 'lib/gitlab/config/loader/yaml'
gl_require 'lib/gitlab/config/loader/multi_doc_yaml'
module Gitlab; module Ci; class Config; end; end; end
gl_require 'lib/gitlab/ci/config/yaml/tags'
gl_require 'lib/gitlab/ci/config/yaml/tags/base'
gl_require 'lib/gitlab/ci/config/yaml/tags/reference'
gl_require 'lib/gitlab/ci/config/yaml/result'
gl_require 'lib/gitlab/ci/config/yaml/loader'
module Gitlab; module Ci; class Config; module Yaml; class Context; end; end; end; end; end
