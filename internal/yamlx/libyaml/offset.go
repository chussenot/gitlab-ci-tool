package libyaml

// Byte offsets for marks. libyaml counts mark.index and mark.column in
// characters; these helpers convert the width of characters in the UTF-8
// working buffer into their width in the input, which is the same for
// UTF-8 input and differs for UTF-16 input.

// inputWidth is the input width of one character whose UTF-8 encoding is
// utf8Width bytes long.
func inputWidth(parser *yaml_parser_t, utf8Width int) int {
	switch parser.encoding {
	case yaml_UTF16LE_ENCODING, yaml_UTF16BE_ENCODING:
		if utf8Width == 4 {
			return 4 // a surrogate pair
		}
		return 2
	default:
		return utf8Width
	}
}

// inputWidthRange is the input width of the characters in
// parser.buffer[from:to].
func inputWidthRange(parser *yaml_parser_t, from, to int) int {
	n := 0
	for i := from; i < to; {
		w := width(parser.buffer[i])
		if w == 0 {
			w = 1
		}
		n += inputWidth(parser, w)
		i += w
	}
	return n
}
