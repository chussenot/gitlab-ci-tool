# frozen_string_literal: true

# The txtar archive format of golang.org/x/tools/txtar: a free-form comment, then files,
# each introduced by a line "-- NAME --". Parse and Format round-trip byte for byte for
# archives whose files end in a newline, as txtar.Format writes them.
module Txtar
  Archive = Struct.new(:comment, :files) # files: Array of [name, data]

  MARKER = /\A-- (.+?) --\z/

  module_function

  def parse(data)
    data = data.b
    comment = +''
    files = []
    current = nil
    data.each_line do |line|
      if (m = line.chomp.match(MARKER)) && !m[1].strip.empty?
        current = [m[1].strip.force_encoding('UTF-8'), +''.b]
        files << current
      elsif current
        current[1] << line
      else
        comment << line
      end
    end
    Archive.new(comment.force_encoding('UTF-8'), files)
  end

  def format(archive)
    out = fix_newline(archive.comment.b).dup
    archive.files.each do |name, body|
      out << "-- #{name} --\n".b << fix_newline(body.b)
    end
    out
  end

  def fix_newline(str)
    str.empty? || str.end_with?("\n") ? str : "#{str}\n".b
  end
end
