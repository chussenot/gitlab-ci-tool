require_relative 'gitlab_shim'
[ "a: !ruby/regexp /ab+c/i\n", "a: !ruby/object:OpenStruct {x: 1}\n", "a: !ruby/object:Object {}\n", "a: !ruby/range 1..3\n" ].each do |y|
  begin
    v = YAML.safe_load(y, permitted_classes: [Symbol, Gitlab::Ci::Config::Yaml::Tags::Reference], permitted_symbols: [], aliases: true)
    puts "#{y.inspect} => #{v.inspect} (#{v['a'].class})"
  rescue Exception => e
    puts "#{y.inspect} => #{e.class}: #{e.message}"
  end
  begin
    r = gitlab_load_content(y) rescue (puts "  gitlab: #{$!.class}: #{$!.message}"; next)
    puts "  gitlab: #{r.inspect[0,200]}"
  end
end
re = Gitlab::UntrustedRegexp.new('(?<block>\$\[\[\s*(?<data>\S{1}.*?\S{1})\s*\]\])')
["$[[ inputs.\na ]]", "$[[\ninputs.a\n]]", "x $[[ inputs.a ]] y"].each { |s| puts "#{s.inspect} => #{re.scan(s).inspect}" }
