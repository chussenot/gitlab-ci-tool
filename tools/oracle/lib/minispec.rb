# frozen_string_literal: true

# A tiny RSpec stand-in, just enough to *execute* GitLab's own spec files so that a
# recorder (mining.rb) can see every configuration they hand to the CI code. GitLab's
# real spec stack (rspec, factories, a database) is not installed in the oracle, and
# static extraction fails on nested `let`s, so the specs are run instead: groups are
# classes, `let` is a memoised method, `where`/`with_them` tables are expanded,
# shared examples are included. Expectations are not evaluated: any method the
# examples call that the oracle lacks (`expect`, `create`, `allow`, `stub_*`, ...) answers a
# Null object, and an example that raises is simply over (what it handed to the
# recorder before raising is kept). Nothing here decides a result: GitLab's code does.
require 'prism'

module MiniSpec
  # Absorbs any call, so `expect(x).to eq(y)` and `create(:project)` are no-ops.
  class Null
    RUN_BLOCK = %i[aggregate_failures freeze_time travel_to].freeze

    def method_missing(name, *args, &block)
      return super if %i[to_ary to_str to_hash to_io to_sym to_int].include?(name)

      block.call if block && RUN_BLOCK.include?(name)
      self
    end

    def respond_to_missing?(name, include_private = false)
      !%i[to_ary to_str to_hash to_io to_sym to_int].include?(name) || super
    end

    def to_s = ''
    def inspect = 'Null'
    def nil? = false
    def ==(other) = equal?(other)
    def coerce(other) = [other, 0]
  end

  # A constant GitLab's spec stack defines (StubRequests, an ActiveRecord model, a factory
  # helper) but the oracle does not: an inert module that absorbs calls, so `include X`
  # and `X.create` in a spec do not end the group or the example.
  module Missing
    def const_missing(name)
      return super unless MiniSpec.tolerant

      const_set(name, Module.new { def self.method_missing(*) = MiniSpec::Null.new; def self.respond_to_missing?(*) = true })
    end
  end

  Example = Struct.new(:group, :description, :block, :file, :line)

  class Registry
    attr_reader :examples, :skipped

    def initialize
      @examples = []
      @skipped = []
      @shared = {}
    end

    def shared = @shared
  end

  class << self
    attr_accessor :registry, :current_example, :tolerant

    def reset!
      self.registry = Registry.new
      self.tolerant = true
      Module.prepend(Missing) unless Module.ancestors.include?(Missing)
    end

    def prism_cache
      @prism_cache ||= {}
    end

    # The `where` call at file:line, parsed, to read a `a | b | c` table.
    def table_rows(file, line)
      tree = prism_cache[file] ||= Prism.parse(File.read(file)).value
      call = find_where(tree, line) or return nil
      body = call.block&.body or return nil
      stmts = body.body
      return nil unless stmts.all? { |s| s.is_a?(Prism::CallNode) && s.name == :| }

      stmts.map { |s| flatten_bar(s).map(&:slice) }
    end

    def find_where(node, line)
      return node if node.is_a?(Prism::CallNode) && node.name == :where && node.block && [node.location.start_line, node.block.location.start_line].include?(line)

      node.compact_child_nodes.each do |c|
        found = find_where(c, line) and return found
      end
      nil
    end

    def flatten_bar(node)
      if node.is_a?(Prism::CallNode) && node.name == :|
        flatten_bar(node.receiver) + node.arguments.arguments
      else
        [node]
      end
    end
  end

  # An example group. Subclass per `describe`/`context`.
  class Group
    class << self
      attr_accessor :parent_group, :title, :subject_class, :examples_here, :hooks, :file

      def build(parent, title, subject_class, file, &block)
        g = Class.new(parent || Group)
        g.parent_group = parent
        g.title = title.to_s
        g.subject_class = subject_class || parent&.subject_class
        g.hooks = []
        g.file = file || parent&.file
        MiniSpec.registry.skipped << [title, 'no block'] unless block
        begin
          g.class_eval(&block) if block
        rescue StandardError, NotImplementedError, LoadError => e
          warn e.backtrace.first(4).join("\n") if ENV['MINE_DEBUG']
          MiniSpec.registry.skipped << ["#{g.full_title} (group body)", "#{e.class}: #{e.message[0, 120]}"]
        end
        g
      end

      def full_title
        [parent_group&.full_title, title].compact.reject(&:empty?).join(' ')
      end

      def describe(*args, **_meta, &block)
        sc = args.first.is_a?(Module) ? args.first : nil
        title = args.map { |a| a.is_a?(Module) ? a.name : a }.join(' ')
        Group.build(self, title, sc, nil, &block)
      end
      alias_method :context, :describe
      alias_method :feature, :describe
      alias_method :xdescribe, :describe

      def it(desc = '', *_args, **_meta, &block)
        return unless block

        loc = block.source_location
        MiniSpec.registry.examples << Example.new(self, "#{full_title} #{desc}".strip, block, loc[0], loc[1])
      end
      alias_method :specify, :it
      alias_method :example, :it
      alias_method :scenario, :it

      def let(name, &block)
        define_method(name) do
          @__memo ||= {}
          @__memo.fetch(name) { @__memo[name] = instance_exec(&block) }
        end
      end

      def let!(name, &block)
        let(name, &block)
        before { __send__(name) }
      end
      alias_method :let_it_be, :let!
      alias_method :let_it_be_with_reload, :let!
      alias_method :let_it_be_with_refind, :let!

      def subject(name = nil, &block)
        let(:__subject, &block)
        let(name) { __subject } if name
      end

      def before(*_args, &block)
        hooks << block
      end
      alias_method :prepend_before, :before

      def after(*) = nil
      def around(*) = nil
      def using(*) = nil
      def skip(*) = nil
      def pending(*) = nil
      def aggregate_failures(*) = nil

      def described_class = subject_class

      # stub_const, stub_feature_flags, ... at group level.
      def method_missing(name, *args, &block)
        Null.new.__send__(name, *args, &block)
      end

      def respond_to_missing?(*) = true

      def shared_examples(name, *_args, &block)
        MiniSpec.registry.shared[name] = block
      end
      alias_method :shared_context, :shared_examples
      alias_method :shared_examples_for, :shared_examples

      def include_examples(name, *args, &_block)
        blk = MiniSpec.registry.shared[name]
        return MiniSpec.registry.skipped << ["include #{name}", 'unknown shared group'] unless blk

        class_exec(*args, &blk)
      end
      alias_method :include_context, :include_examples

      def it_behaves_like(name, *args, &extra)
        blk = MiniSpec.registry.shared[name]
        return MiniSpec.registry.skipped << ["it_behaves_like #{name}", 'unknown shared group'] unless blk

        g = Group.build(self, "behaves like #{name}", nil, nil) { class_exec(*args, &blk) }
        g.class_eval(&extra) if extra
      end
      alias_method :it_should_behave_like, :it_behaves_like

      # rspec-parameterized: `where(:a, :b) do ... end` then `with_them do ... end`.
      def where(*vars, **_opts, &block)
        rows = nil
        file, line = block.source_location
        cells = MiniSpec.table_rows(file, line)
        if cells
          rows = cells.filter_map do |row|
            row.map { |src| class_eval(src, file, line) }
          rescue StandardError, NotImplementedError => e
            MiniSpec.registry.skipped << ["#{full_title} table row", "#{e.class}: #{e.message[0, 100]}"]
            nil
          end
        else
          rows = Array(class_exec(&block))
          rows = rows.map { |r| vars.size == 1 ? [r] : Array(r) }
        end
        @where = [vars, rows]
      end

      def with_them(&block)
        return unless @where

        vars, rows = @where
        rows.each do |row|
          Group.build(self, 'with_them', nil, nil) do
            vars.zip(row).each { |v, val| let(v) { val } }
            class_eval(&block)
          end
        end
      end
    end

    # Hooks of every ancestor group, outermost first.
    def self.all_hooks
      (parent_group ? parent_group.all_hooks : []) + hooks
    end

    def described_class = self.class.described_class

    def subject = __subject

    def __subject
      sc = described_class
      sc.respond_to?(:new) ? sc.new : Null.new
    end

    def is_expected = (subject; Null.new)

    def expect(*, &block)
      begin
        block&.call
      rescue StandardError, NotImplementedError
        nil
      end
      Null.new
    end
    alias_method :expect_any_instance_of, :expect

    def method_missing(name, *args, &block)
      Null.new.__send__(name, *args, &block)
    end

    def respond_to_missing?(*) = true
  end

  # Loads a spec file: strips the requires of the spec helpers, evaluates the rest.
  module DSL
    def describe(*args, **meta, &block)
      sc = args.first.is_a?(Module) ? args.first : nil
      title = args.map { |a| a.is_a?(Module) ? a.name : a }.join(' ')
      Group.build(nil, title, sc, MiniSpec.loading_file, &block)
    end
    alias_method :context, :describe

    def shared_examples(name, *_args, &block) = MiniSpec.registry.shared[name] = block
    alias_method :shared_context, :shared_examples
    alias_method :shared_examples_for, :shared_examples
  end

  class << self
    attr_accessor :loading_file

    def load_file(path)
      self.loading_file = path
      src = File.read(path).gsub(%r{^[ \t]*require(_relative)? ['"](spec_helper|fast_spec_helper|support/[^'"]*|\.\./[^'"]*)['"][ \t]*$}, '')
      TOPLEVEL_BINDING.eval(src, path)
    rescue StandardError, NotImplementedError, LoadError, SyntaxError => e
      registry.skipped << [path, "load: #{e.class}: #{e.message[0, 160]}"]
    end

    # Runs every registered example; `on_example` sees each one before it runs.
    def run_all
      registry.examples.each do |ex|
        self.current_example = ex
        inst = ex.group.new
        begin
          ex.group.all_hooks.each { |h| inst.instance_exec(&h) }
          inst.instance_exec(&ex.block)
        rescue StandardError, NotImplementedError, SystemStackError, LoadError => e
          registry.skipped << [ex.description, "#{e.class}: #{e.message[0, 100]}"] unless e.is_a?(SystemStackError)
        end
      end
    end
  end

  RSpecModule = Module.new do
    extend DSL

    def self.configure(*) = nil

    const_set(:Parameterized, Module.new { const_set(:TableSyntax, Module.new) })
    const_set(:Matchers, Module.new)
  end
end

RSpec = MiniSpec::RSpecModule unless defined?(RSpec)
