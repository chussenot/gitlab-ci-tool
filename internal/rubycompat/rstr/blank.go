package rstr

import "strings"

// Blank is String#blank? as GitLab runs it. GitLab's Gemfile loads the gem
// fast_blank after Rails, so the method is the gem's and not ActiveSupport's:
// a string is blank when it holds only ASCII white space and null bytes. A
// Unicode space (U+00A0, U+2028) is not blank.
func Blank(s string) bool { return strings.Trim(s, " \t\n\v\f\r\x00") == "" }
