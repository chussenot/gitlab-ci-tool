# frozen_string_literal: true

require 'base64'

# Ruby values to the oracle's JSON value model (docs/reference/fixture-format.md):
# hashes keep their order, keys become strings, and what JSON cannot carry becomes a
# single-key tagged object. Every string, keys included, goes through `text`.
module OracleEncode
  INT64 = (-(2**63))..((2**63) - 1)

  # A Ruby object's default `inspect`, `#<Class::Name:0x00007f...>`, carries the
  # object's address, which changes on every run. GitLab shows one when a YAML node
  # it cannot stringify (a `!reference` used as a mapping key) reaches a key or an
  # error message; errors downcase it. The address is replaced by a fixed one.
  OBJECT_ADDRESS = /(#<[A-Za-z_][A-Za-z0-9_:]*:0x)\h+/
  ADDRESS_PLACEHOLDER = '\\1XXXXXXXX'

  Unsupported = Class.new(StandardError)

  module_function

  def value(obj)
    case obj
    when nil, true, false then obj
    when Hash then object(obj)
    when Array then obj.map { |v| value(v) }
    when Symbol then { '$sym' => obj.to_s }
    when String then string(obj)
    when Integer then INT64.cover?(obj) ? obj : { '$bigint' => obj.to_s }
    when Float
      return { '$float' => 'nan' } if obj.nan?
      return { '$float' => obj.positive? ? 'inf' : '-inf' } if obj.infinite?

      obj
    else
      raise Unsupported, "no JSON encoding for #{obj.class}: #{obj.inspect[0, 200]}"
    end
  end

  def object(obj)
    obj.each_with_object({}) do |(k, v), h|
      name = key(k)
      raise Unsupported, "two keys encode to #{name.inspect}" if h.key?(name)

      h[name] = value(v)
    end
  end

  # Keys are stringified the way `deep_stringify_keys` (and so merged_yaml) does.
  def key(obj)
    text(obj.is_a?(String) ? utf8(obj) : obj.to_s)
  end

  def string(str)
    utf = utf8(str)
    utf.nil? ? { '$bytes' => Base64.strict_encode64(str.b) } : text(utf)
  end

  # A message or key with object addresses normalised (OBJECT_ADDRESS).
  def text(str)
    return str unless str.is_a?(String) && str.valid_encoding? && str.include?('#<')

    str.gsub(OBJECT_ADDRESS, ADDRESS_PLACEHOLDER)
  end

  def utf8(str)
    s = str.encoding == Encoding::UTF_8 ? str : str.dup.force_encoding(Encoding::UTF_8)
    s.valid_encoding? ? s : nil
  end
end
