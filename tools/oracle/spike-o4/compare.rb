#!/usr/bin/env ruby
# frozen_string_literal: true

# Spike gct-djd: both routes' answers side by side, as Markdown.
#
#   ruby compare.rb results-a.json results-b.json > results.md
#
# Compares the outcome and, per job, its name, stage, `when`, `allow_failure`, failure
# reason and tags (case 11: only whether each variable is unset, empty or has a value). Exits 1 when a
# disagreement is not in EXPLAINED or RUNTIME, or when an explanation matches nothing.

require 'json'

DRIVERS = %w[lint service real].freeze

# [driver, case/context pattern] => why route A and that driver of route B differ.
EXPLAINED = {
  ['lint', %r{/push-update\z}] =>
    'Route B asks another question: the lint API passes no `before` commit (lib/gitlab/ci/lint.rb:131-134), so ' \
    'GitLab knows no changed paths and every `changes` holds. Route A is right for this push.',
  ['lint', %r{\A10-all-filtered/push\z}] =>
    'Same outcome; the lint API also lists the seeded .pre job of the pipeline it refused. Route A lists the jobs of a created pipeline only.',
  ['lint', %r{\A13-failed-rules/push-tag\z}] =>
    'Same job. The lint API has no field for the failure reason of a job, so it shows a job that failed at creation as any other.'
}.freeze

# Variables of case 11 that no context decides, so a difference is listed apart.
RUNTIME = {
  'CI_PAGES_DOMAIN' => 'GitLab Pages: an instance setting and a project feature. Route A models a project without Pages.',
  'CI_PAGES_HOSTNAME' => 'As CI_PAGES_DOMAIN.',
  'CI_PROJECT_REPOSITORY_LANGUAGES' => 'A background job detects the languages after a push. Route A models a project with none detected.',
  'CI_PIPELINE_IID' => 'Empty in every dry run, set in a created pipeline (lib/gitlab/ci/pipeline/chain/seed.rb:26). Route A equals the dry run.'
}.freeze

def tag(id, text)
  name, value = text.split('=', 2)
  return text unless id.start_with?('11-')

  "#{name} #{if value == "$#{name}" then 'unset' elsif value.empty? then 'empty' else 'set' end}"
end

def facts(id, answer)
  answer['jobs'].flat_map do |job|
    ["#{job['name']} (#{job['stage']}): #{job['when']}#{', may fail' if job['allow_failure']}#{", failed: #{job['failure_reason']}" if job['failure_reason']}"] +
      job['tags'].map { |t| tag(id, t) }
  end
end

a, b = ARGV.first(2).map { |f| JSON.parse(File.read(f)) }
used = []
unexplained = []
notes = []
seen_runtime = Hash.new { |h, k| h[k] = [] }
puts <<~INTRO
  # Spike gct-djd: both routes, side by side

  Written by `compare.rb`. `lint`, `service` and `real` are the three ways to ask route B
  ([README](README.md)). `same`: same outcome and jobs, each with the same stage, `when`,
  `allow_failure`, failure reason and tags. `workflow:rules` shows as the outcome
  `filtered_by_workflow_rules`; `none, agrees`: GitLab kept no pipeline, as route A says.

INTRO
puts '| Case / context | Route A | B lint | B service | B real pipeline |', '|---|---|---|---|---|'
a.each do |id, left|
  cells = DRIVERS.map do |driver|
    right = b.dig(id, driver)
    next 'cannot ask' unless right
    # GitLab keeps no pipeline that the workflow or an empty job list stopped: nothing to read back.
    next 'none, agrees' if driver == 'real' && right['outcome'] == 'no pipeline' && left['outcome'].start_with?('filtered_by')

    minus = facts(id, left) - facts(id, right)
    plus = facts(id, right) - facts(id, left)
    runtime = RUNTIME.keys.select { |name| (minus + plus).any? { |f| f.start_with?("#{name} ") } }
    seen_runtime[driver] |= runtime
    [minus, plus].each { |facts| facts.reject! { |f| runtime.include?(f.split.first) } }
    next "same#{", but #{runtime.size} runtime facts" if runtime.any?}" if left['outcome'] == right['outcome'] && minus.empty? && plus.empty?

    key, why = EXPLAINED.find { |(d, pattern), _| d == driver && pattern.match?(id) }
    key ? used << key : unexplained << "#{id} #{driver}"
    parts = ["B says #{right['outcome']}", *("only A: #{minus.join('; ')}" if minus.any?), *("only B: #{plus.join('; ')}" if plus.any?)]
    parts << right['errors'].first if right['errors'].any? && right['errors'] != left['errors']
    notes << "- **#{id}, #{driver}.** #{parts.join('. ')}. *#{why || 'NOT EXPLAINED'}*"
    'differs'
  end
  answer = left['jobs'].map { |j| "#{j['name']}: #{j['when']}" }.join(', ')
  answer = "#{left['outcome']}: #{left['errors'].join(' ')}" unless left['outcome'] == 'created'
  puts "| #{id} | #{answer} | #{cells.join(' | ')} |"
end
puts '', '## Disagreements', '', notes
puts '', '## Runtime facts that differ in case 11', ''
RUNTIME.each { |name, why| puts "- `#{name}` (#{DRIVERS.select { |d| seen_runtime[d].include?(name) }.join(', ')}). #{why}" }
stale = (EXPLAINED.keys - used) + (RUNTIME.keys - seen_runtime.values.flatten)
warn "not explained: #{unexplained.join(', ')}" if unexplained.any?
warn "explanations that match nothing: #{stale.inspect}" if stale.any?
exit(1) if unexplained.any? || stale.any?
