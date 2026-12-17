# frozen_string_literal: true

require 'base64'

# Ruby values to the oracle's JSON value model (docs/reference/fixture-format.md):
# hashes keep their order, keys become strings, and what JSON cannot carry becomes a
# single-key tagged object.
module OracleEncode
  INT64 = (-(2**63))..((2**63) - 1)

  Unsupported = Class.new(StandardError)

  module_function

  def value(obj)
    case obj
    when nil, true, false then obj
    when Hash then obj.each_with_object({}) { |(k, v), h| h[key(k)] = value(v) }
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

  # Keys are stringified the way `deep_stringify_keys` (and so merged_yaml) does.
  def key(obj)
    obj.is_a?(String) ? utf8(obj) : obj.to_s
  end

  def string(str)
    utf = utf8(str)
    utf.nil? ? { '$bytes' => Base64.strict_encode64(str.b) } : utf
  end

  def utf8(str)
    s = str.encoding == Encoding::UTF_8 ? str : str.dup.force_encoding(Encoding::UTF_8)
    s.valid_encoding? ? s : nil
  end
end
