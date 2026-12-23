# frozen_string_literal: true

# Loads GitLab's CI configuration code from a pinned checkout, outside Rails, the way
# GitLab's own spec/fast_spec_helper.rb does: ActiveSupport, the in-tree gems, then
# spec/rails_autoload.rb (Zeitwerk over lib/ and ee/lib/ with GitLab's inflections and
# the EE module injection). What fast_spec_helper gets from the database or Rails
# (application settings, feature flags, ActiveRecord models, routes) is replaced by the
# infrastructure stubs in stubs.rb; no file of lib/gitlab/ci or lib/gitlab/config is
# stubbed.

module OracleBoot
  module_function

  def gitlab_dir
    ENV.fetch('GITLAB_DIR')
  end

  # One of GitLab's initializers, run as shipped.
  def load_initializer(path)
    load File.join(gitlab_dir, path)
  end

  def load!
    ENV['RAILS_ENV'] ||= 'production'
    ENV['BUNDLE_GEMFILE'] ||= File.expand_path('../Gemfile', __dir__)
    ENV['BUNDLE_PATH'] ||= ENV.fetch('ORACLE_BUNDLE_PATH') do
      File.join(Dir.home, '.cache', 'gitlab-ci-tool', 'oracle', 'bundle')
    end
    ENV['BUNDLE_FROZEN'] = 'true'
    require 'bundler/setup'

    Encoding.default_external = 'UTF-8'
    # Shims for gems the oracle does not install (see lib/shims/).
    $LOAD_PATH.unshift File.join(__dir__, 'shims')
    %w[gitlab-utils gitlab-safe_request_store gitlab-ci-config].each do |gem|
      $LOAD_PATH.unshift File.join(gitlab_dir, 'gems', gem, 'lib')
    end

    # fast_spec_helper.rb: slower_app_requires, then app_requires.
    require 'active_support/all'
    # Production eager-loads ActiveSupport (OrderedHash is in its eager_autoload
    # block), and ordered_hash.rb registers a global YAML !!omap domain type that
    # changes what Psych.safe_load does with !!omap: GitLab's loader then answers
    # "Invalid YAML syntax" (spec/lib/gitlab/config/loader/yaml_spec.rb requires
    # it "to reproduce the production behavior"). active_support/all leaves it
    # autoloaded, so it is required here.
    require 'active_support/ordered_hash'
    # GitLab's Gemfile loads fast_blank after Rails, so String#blank? is the gem's, not
    # ActiveSupport's: a null byte is blank there. A real instance answers an include of "\0"
    # with "does not have a valid subkey", not with the crash ActiveSupport's leads to.
    require 'fast_blank'
    require 'active_model' # Rails loads it; entry validators are ActiveModel validators
    require 'tsort' # loaded by Rails at boot; YamlProcessor::Dag includes it
    require 'rack/utils' # loaded by Rails; include:remote `integrity:` compares with Rack::Utils.secure_compare
    require 'gitlab/utils/all'
    # config/application.rb's Bundler.require, for the gems CI config code uses.
    %w[gitlab_chronic_duration gitlab-chronic re2 json_schemer batch-loader addressable/uri oj].each { |lib| require lib }
    # config/initializers/chronic_duration.rb (its only line): production raises on a
    # bad duration, which is what makes `timeout: 'a1'` "should be a duration".
    ChronicDuration.raise_exceptions = true
    # Regexp.timeout = 40: a Ruby regexp of GitLab's own that backtracks without end on a
    # case's text raises Regexp::TimeoutError instead of hanging the recording.
    load_initializer('config/initializers/regexp.rb')
    # config/application.rb puts config/locales on the I18n load path: en.yml
    # renames the storage units (64 KiB, not 64 KB) and other default messages.
    I18n.load_path << File.join(gitlab_dir, 'config/locales/en.yml')
    # GitLab's own I18n backend (GettextI18nRails::Backend, which this file installs) marks
    # what a translation returns as UTF-8. errors.full_messages is one, so a message that
    # holds a non-ASCII `!!binary` string becomes text there, and Validator#messages lowers,
    # joins or refuses it as text (read in a real 19.7.0-ee with gitlab-rails runner, bead gct-hol).
    require 'gettext_i18n_rails'
    # config/initializers_before_autoloader/001_fast_gettext.rb, with a repository that finds
    # nothing in place of locale/ (not in the checkout): GitLab ships no translations for :en.
    FastGettext.add_text_domain('gitlab', type: :base)
    FastGettext.default_text_domain = 'gitlab'
    require File.join(gitlab_dir, 'lib/gitlab/i18n.rb')
    Gitlab::I18n.send(:setup_default_locale, :en)
    # Oj in rails mode, and ActiveSupport's to_json through it (Gitlab::Json::RailsEncoder):
    # the Matcher prints an include location with to_json, and floats differ.
    load_initializer('config/initializers_before_autoloader/oj.rb')
    require 'gitlab_ci_config'
    # rails_autoload.rb pushes relative directories (lib, ee/lib): GitLab runs it from
    # the checkout root.
    Dir.chdir(gitlab_dir) { require File.join(gitlab_dir, 'spec/rails_autoload.rb') }
    load_initializer('config/initializers/active_support_json.rb')
    # URI.parse refuses more than 15,000 characters (OracleFake::RemoteRequest calls it).
    load_initializer('config/initializers/uri.rb')

    require_relative 'stubs'
    OracleStubs.install!(gitlab_dir)
  end
end
