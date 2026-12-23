# frozen_string_literal: true

# Field paths where two decoded JSON values differ.
def diff_fields(old, new, path = '')
  if old.is_a?(Hash) && new.is_a?(Hash)
    (old.keys | new.keys).flat_map { |k| diff_fields(old[k], new[k], "#{path}/#{k}") }
  elsif old.is_a?(Array) && new.is_a?(Array) && old.size == new.size
    old.each_index.flat_map { |i| diff_fields(old[i], new[i], "#{path}/#{i}") }
  else
    old == new ? [] : [path.empty? ? '/' : path]
  end
end
