# frozen_string_literal: true

# The txtar archive format of golang.org/x/tools/txtar: a free-form comment, then files,
# each introduced by a line "-- NAME --". Unlike golang.org/x/tools/txtar, content is
# kept exactly as written, with no newline fix-up, as internal/compat/txtar.go reads it
# (the Go reader is the contract). A file can therefore end without a newline, but only
# as the last member: anything before a marker ends with the newline that precedes the
# marker. Parse and format round-trip byte for byte.
module Txtar
  Archive = Struct.new(:comment, :files) # files: Array of [name, data]

  MARKER = /\A-- (.+?) --\z/

  Unrepresentable = Class.new(StandardError)
  Malformed = Class.new(StandardError)

  module_function

  def parse(data)
    data = data.b
    comment = +''
    files = []
    current = nil
    data.each_line do |line|
      if (m = line.chomp.match(MARKER)) && !m[1].strip.empty?
        name = m[1].strip.force_encoding('UTF-8')
        # As internal/compat/txtar.go refuses it: which copy would be the file?
        raise Malformed, "txtar: file #{name.inspect} appears twice" if files.any? { |n, _| n == name }

        current = [name, +''.b]
        files << current
      elsif current
        current[1] << line
      else
        comment << line
      end
    end
    Archive.new(comment.force_encoding('UTF-8'), files)
  end

  # Raises Unrepresentable when a member other than the last (or the comment, when
  # files follow) is not empty and does not end in a newline: the marker after it
  # would join its last line, and the archive would not read back as written.
  def format(archive)
    parts = [['the comment', archive.comment.b]] + archive.files.map { |name, body| [name, body.b] }
    parts[0...-1].each do |name, body|
      next if body.empty? || body.end_with?("\n")

      raise Unrepresentable, "#{name} does not end in a newline and is not the archive's last member"
    end

    out = archive.comment.b.dup
    archive.files.each { |name, body| out << "-- #{name} --\n".b << body.b }
    out
  end

  # files + [member], except that a last file without a final newline stays last:
  # member goes just before it. The recorder appends its expected/ file this way.
  def append(files, member)
    last = files.last
    return files + [member] if last.nil? || last[1].empty? || last[1].end_with?("\n")

    files[0...-1] + [member, last]
  end
end
