require 'json'
Encoding.default_external = 'UTF-8'
require 'yaml'
require 'set'
require 'tsort'
require 'active_support'
require 'active_support/all'
require 'active_model'
require 'zeitwerk'

$LOAD_PATH.unshift File.join(UPSTREAM, 'gems/gitlab-utils/lib')
require 'gitlab/utils/all'

require_relative 'stubs'

loader = Zeitwerk::Loader.new
loader.inflector.inflect('api' => 'API', 'http' => 'HTTP', 'cli' => 'CLI', 'json_formatter' => 'JSONFormatter')
loader.push_dir(File.join(UPSTREAM, 'lib'))
loader.push_dir(File.join(UPSTREAM, 'gems/gitlab-ci-config/lib'))
# Files that Zeitwerk must not touch (non-conforming or not wanted)
%w[lib/support lib/tasks lib/generators lib/gitlab/utils lib/gitlab/utils.rb lib/gitlab_ci_config.rb
   gems/gitlab-ci-config/lib/gitlab_ci_config.rb gems/gitlab-ci-config/lib/gitlab_ci_config lib/api lib/container_registry
   lib/gitlab/ci/templates].each do |p|
  full = File.join(UPSTREAM, p)
  loader.ignore(full) if File.exist?(full)
end
loader.setup
