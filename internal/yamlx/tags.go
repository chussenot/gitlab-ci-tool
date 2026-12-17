// Upstream: lib/gitlab/config/loader/yaml.rb
// Upstream: lib/gitlab/ci/config/yaml/loader.rb

package yamlx

// Tag names, the restricted class loader and the exceptions Psych raises
// while building values (psych 5.2.2 lib/psych/class_loader.rb,
// lib/psych/exception.rb), as GitLab's safe_load configures them: permitted
// classes Symbol and Gitlab::Ci::Config::Yaml::Tags::Reference (yaml.rb:30,
// loader.rb:10,55), no permitted symbol list, aliases allowed.

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const (
	// yamlTagPrefix is what libyaml expands the "!!" handle to.
	yamlTagPrefix = "tag:yaml.org,2002:"
	// tagReference is the tag Ci::Config::Yaml::Loader registers with
	// Psych.add_tag (loader.rb:62-68), a Psych load tag.
	tagReference = "!reference"
	// referenceClass is the class the !reference load tag names.
	referenceClass = "Gitlab::Ci::Config::Yaml::Tags::Reference"
	// tagTimeWithZone is the load tag ActiveSupport registers.
	tagTimeWithZone = "!ruby/object:ActiveSupport::TimeWithZone"
	// omapDomainKey is the domain type active_support/ordered_hash adds
	// (YAML.add_builtin_type("omap")), which production GitLab loads.
	omapDomainKey = "tag:yaml.org,2002:omap"
)

// shortTag writes an expanded tag in its short form: "tag:yaml.org,2002:str"
// is "!!str"; other tags are returned as they are.
func shortTag(tag string) string {
	if rest, ok := strings.CutPrefix(tag, yamlTagPrefix); ok {
		return "!!" + rest
	}
	return tag
}

// The tag patterns of Psych::Visitors::ToRuby, in its order.
var (
	reStrTag         = regexp.MustCompile(`^!(?:str|ruby/string)(?::(.*))?$`)
	reSymTag         = regexp.MustCompile(`^!ruby/sym(bol)?:?(.*)?$`)
	reSeqClassTag    = regexp.MustCompile(`^!(?:seq|ruby/array):(.*)$`)
	reStructTag      = regexp.MustCompile(`^!ruby/struct:?(.*)?$`)
	reObjectTag      = regexp.MustCompile(`^!ruby/object:?(.*)?$`)
	reRubyArrayTag   = regexp.MustCompile(`^!ruby/array:(.*)$`)
	reExceptionTag   = regexp.MustCompile(`^!ruby/exception:?(.*)?$`)
	reHashIvarsTag   = regexp.MustCompile(`^!ruby/hash-with-ivars(?::(.*))?$`)
	reMapClassTag    = regexp.MustCompile(`^!map:(.*)$`)
	reHashClassTag   = regexp.MustCompile(`^!ruby/hash:(.*)$`)
	reMarshalableTag = regexp.MustCompile(`^!ruby/marshalable:(.*)$`)
	reDomainStrip    = regexp.MustCompile(`^[!/]*`)
	reDomainYear     = regexp.MustCompile(`(,[0-9]+)/`)
	reDomainHasTag   = regexp.MustCompile(`^(?:tag:|x-private)`)
)

// submatch returns the first group of re in s: its text, whether re
// matched, and whether the group took part (Ruby's $1 being nil or not).
func submatch(re *regexp.Regexp, s string) (group string, matched, set bool) {
	m := re.FindStringSubmatchIndex(s)
	if m == nil {
		return "", false, false
	}
	if m[2] < 0 {
		return "", true, false
	}
	return s[m[2]:m[3]], true, true
}

// isOmapDomain reports whether a node tagged tag gets the !!omap domain type
// block after it is built (ToRuby#accept): the tag, stripped of leading "!"
// and "/", with "<domain>,<year>/" read as "<domain>,<year>:" and "tag:"
// prefixed, is tag:yaml.org,2002:omap.
func isOmapDomain(tag string) bool {
	if tag == "" {
		return false
	}
	key := reDomainStrip.ReplaceAllString(tag, "")
	if loc := reDomainYear.FindStringSubmatchIndex(key); loc != nil {
		key = key[:loc[0]] + key[loc[2]:loc[3]] + ":" + key[loc[1]:]
	}
	if !reDomainHasTag.MatchString(key) {
		key = "tag:" + key
	}
	return key == omapDomainKey
}

// rclass is what the restricted class loader returns for a permitted name.
type rclass int

const (
	rcNone      rclass = iota // nil: the name was empty (or absent)
	rcSymbol                  // Symbol
	rcReference               // Gitlab::Ci::Config::Yaml::Tags::Reference
)

// resolveClass is ClassLoader::Restricted#load: nil for an empty name, the
// class for a permitted one, DisallowedClass otherwise.
func resolveClass(name string) (rclass, error) {
	switch name {
	case "":
		return rcNone, nil
	case "Symbol":
		return rcSymbol, nil
	case referenceClass:
		return rcReference, nil
	}
	return rcNone, disallowed(name)
}

// failKind classifies what the Ruby code raises.
type failKind uint8

const (
	// failDisallowed is Psych::DisallowedClass (a Psych::Exception).
	failDisallowed failKind = iota + 1
	// failUnknownAnchor is Psych::AnchorNotDefined (a Psych::Exception).
	failUnknownAnchor
	// failArgument is an ArgumentError, which GitLab rescues as
	// "Invalid YAML syntax".
	failArgument
	// failUncaught is any other Ruby exception: GitLab does not rescue it
	// and the request fails with a server error.
	failUncaught
	// failUnsupported is a value GitLab builds that the tool cannot
	// represent (a Class or Encoding object, a recursive reference payload).
	failUnsupported
)

// failure is an exception raised while building a value. The constructor
// fills in where it happened.
type failure struct {
	kind failKind
	// arg is the class (failDisallowed), the anchor (failUnknownAnchor), or
	// the Ruby exception class (failUncaught).
	arg string
	// msg is the Ruby message (failArgument, failUncaught) or the tool's
	// explanation (failUnsupported).
	msg string
	// feature is the compatibility feature id of a failUnsupported.
	feature string
	node    *ynode
	located bool
	path    *lpath
}

func (f *failure) Error() string {
	switch f.kind {
	case failDisallowed:
		return "Tried to load unspecified class: " + f.arg
	case failUnknownAnchor:
		return "An alias referenced an unknown anchor: " + f.arg
	case failArgument:
		return "ArgumentError: " + f.msg
	case failUncaught:
		return f.arg + ": " + f.msg
	}
	return f.msg
}

func disallowed(class string) *failure { return &failure{kind: failDisallowed, arg: class} }

func argumentError(msg string) *failure { return &failure{kind: failArgument, msg: msg} }

func uncaught(class, msg string) *failure { return &failure{kind: failUncaught, arg: class, msg: msg} }

func unsupported(feature, msg string) *failure {
	return &failure{kind: failUnsupported, feature: feature, msg: msg}
}

// noMethod is the NoMethodError Ruby raises for a call on the wrong type.
func noMethod(method, receiver string) *failure {
	return uncaught("NoMethodError", fmt.Sprintf("undefined method '%s' for %s", method, receiver))
}

// rubyClassOf names the Ruby class of a built value, for messages.
func rubyClassOf(n *tree.Node) string {
	switch n.Kind() {
	case tree.KindNull:
		return "nil"
	case tree.KindBool:
		if b, _ := n.Bool(); b {
			return "true"
		}
		return "false"
	case tree.KindInt:
		return "an instance of Integer"
	case tree.KindFloat:
		return "an instance of Float"
	case tree.KindStr, tree.KindBytes, tree.KindTmpl:
		return "an instance of String"
	case tree.KindSym:
		return "an instance of Symbol"
	case tree.KindSeq:
		return "an instance of Array"
	case tree.KindMap:
		return "an instance of Hash"
	case tree.KindRef:
		return "an instance of " + referenceClass
	}
	return "an object"
}

// frozenClassName is the Ruby class name of an immediate value.
func frozenClassName(n *tree.Node) string {
	switch n.Kind() {
	case tree.KindNull:
		return "NilClass"
	case tree.KindBool:
		if b, _ := n.Bool(); b {
			return "TrueClass"
		}
		return "FalseClass"
	case tree.KindInt:
		return "Integer"
	case tree.KindFloat:
		return "Float"
	}
	return "Symbol"
}

// isFrozenValue reports whether Ruby's value for n is frozen or immediate
// (nil, booleans, numbers, symbols), on which instance_variable_set raises
// FrozenError.
func isFrozenValue(n *tree.Node) bool {
	switch n.Kind() {
	case tree.KindNull, tree.KindBool, tree.KindInt, tree.KindFloat, tree.KindSym:
		return true
	}
	return false
}

// ivarName returns the instance variable name ToRuby#init_with makes for a
// member key (:"@#{k.to_s.sub(/^@/, ”)}"), and whether Ruby accepts it.
func ivarName(key *tree.Node) bool {
	var s string
	switch key.Kind() {
	case tree.KindStr, tree.KindSym, tree.KindBytes:
		s, _ = key.Text()
		if b, ok := key.Bytes(); ok {
			s = string(b)
		}
	case tree.KindBool:
		s = "false"
		if b, _ := key.Bool(); b {
			s = "true"
		}
	case tree.KindFloat:
		f, _ := key.Float()
		switch {
		case f != f:
			s = "NaN"
		case math.IsInf(f, 1):
			s = "Infinity"
		default:
			return false // "-Infinity", or digits first
		}
	default:
		return false // "" (nil), digits, or an inspect string
	}
	s = strings.TrimPrefix(s, "@")
	return isIdentifier(s)
}

// isIdentifier reports whether s is a Ruby identifier (what may follow "@"
// in an instance variable name): a letter, "_" or non-ASCII character, then
// letters, digits, "_" or non-ASCII characters.
func isIdentifier(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_' || r >= utf8.RuneSelf || unicode.IsLetter(r) && r < utf8.RuneSelf:
		case i > 0 && '0' <= r && r <= '9':
		default:
			return false
		}
	}
	return true
}

// rubyEncodingNames is Encoding.name_list of Ruby 3.4.13, the names
// Encoding.find accepts (case-insensitively); !ruby/encoding with another
// name raises ArgumentError.
var rubyEncodingNames = func() map[string]bool {
	names := "646 ANSI_X3.4-1968 ASCII ASCII-8BIT BINARY Big5 Big5-HKSCS Big5-HKSCS:2008 Big5-UAO CESU-8 CP1250 CP1251 CP1252 CP1253 CP1254 CP1255 CP1256 CP1257 CP1258 CP437 CP50220 CP50221 CP51932 CP65000 CP65001 CP720 CP737 CP775 CP850 CP852 CP855 CP857 CP860 CP861 CP862 CP863 CP864 CP865 CP866 CP869 CP874 CP878 CP932 CP936 CP949 CP950 CP951 EUC-CN EUC-JIS-2004 EUC-JISX0213 EUC-JP EUC-KR EUC-TW Emacs-Mule GB12345 GB18030 GB1988 GB2312 GBK IBM037 IBM437 IBM720 IBM737 IBM775 IBM850 IBM852 IBM855 IBM857 IBM860 IBM861 IBM862 IBM863 IBM864 IBM865 IBM866 IBM869 ISO-2022-JP ISO-2022-JP-2 ISO-2022-JP-KDDI ISO-8859-1 ISO-8859-10 ISO-8859-11 ISO-8859-13 ISO-8859-14 ISO-8859-15 ISO-8859-16 ISO-8859-2 ISO-8859-3 ISO-8859-4 ISO-8859-5 ISO-8859-6 ISO-8859-7 ISO-8859-8 ISO-8859-9 ISO2022-JP ISO2022-JP2 ISO8859-1 ISO8859-10 ISO8859-11 ISO8859-13 ISO8859-14 ISO8859-15 ISO8859-16 ISO8859-2 ISO8859-3 ISO8859-4 ISO8859-5 ISO8859-6 ISO8859-7 ISO8859-8 ISO8859-9 KOI8-R KOI8-U MacJapan MacJapanese PCK SJIS SJIS-DoCoMo SJIS-KDDI SJIS-SoftBank Shift_JIS TIS-620 UCS-2BE UCS-4BE UCS-4LE US-ASCII UTF-16 UTF-16BE UTF-16LE UTF-32 UTF-32BE UTF-32LE UTF-7 UTF-8 UTF-8-HFS UTF-8-MAC UTF8-DoCoMo UTF8-KDDI UTF8-MAC UTF8-SoftBank Windows-1250 Windows-1251 Windows-1252 Windows-1253 Windows-1254 Windows-1255 Windows-1256 Windows-1257 Windows-1258 Windows-31J Windows-874 csWindows31J ebcdic-cp-us euc-jp-ms eucCN eucJP eucJP-ms eucKR eucTW external filesystem internal locale macCentEuro macCroatian macCyrillic macGreek macIceland macRoman macRomania macThai macTurkish macUkraine stateless-ISO-2022-JP stateless-ISO-2022-JP-KDDI"
	m := map[string]bool{}
	for _, n := range strings.Fields(names) {
		m[strings.ToLower(n)] = true
	}
	return m
}()
