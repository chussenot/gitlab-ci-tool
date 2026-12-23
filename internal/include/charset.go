// Upstream: gem:httparty-0.24.3/lib/httparty/text_encoder.rb
// Upstream: lib/gitlab/config/loader/multi_doc_yaml.rb:43-53

package include

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// The names Encoding.find knows in Ruby 3.3.14 and 3.4.13, whatever their case, but
// for those readCharset names: otherCharsets are ASCII-compatible
// (Encoding#ascii_compatible?), wideCharsets are not. The first four of otherCharsets
// are the settings of the server's process.
const (
	otherCharsets = ` external filesystem internal locale
 Big5 Big5-HKSCS Big5-HKSCS:2008 Big5-UAO CESU-8 CP1250 CP1251 CP1252 CP1253 CP1254 CP1255 CP1256 CP1257 CP1258
 CP437 CP51932 CP720 CP737 CP775 CP850 CP852 CP855 CP857 CP860 CP861 CP862 CP863 CP864 CP865 CP866 CP869 CP874
 CP878 CP932 CP936 CP949 CP950 CP951 EUC-CN EUC-JIS-2004 EUC-JISX0213 EUC-JP EUC-KR EUC-TW Emacs-Mule GB12345
 GB18030 GB1988 GB2312 GBK IBM437 IBM720 IBM737 IBM775 IBM850 IBM852 IBM855 IBM857 IBM860 IBM861 IBM862 IBM863
 IBM864 IBM865 IBM866 IBM869 ISO-8859-10 ISO-8859-11 ISO-8859-13 ISO-8859-14 ISO-8859-15 ISO-8859-16 ISO-8859-2
 ISO-8859-3 ISO-8859-4 ISO-8859-5 ISO-8859-6 ISO-8859-7 ISO-8859-8 ISO-8859-9 ISO8859-10 ISO8859-11 ISO8859-13
 ISO8859-14 ISO8859-15 ISO8859-16 ISO8859-2 ISO8859-3 ISO8859-4 ISO8859-5 ISO8859-6 ISO8859-7 ISO8859-8 ISO8859-9
 KOI8-R KOI8-U MacJapan MacJapanese PCK SJIS SJIS-DoCoMo SJIS-KDDI SJIS-SoftBank Shift_JIS TIS-620 UTF-8-HFS
 UTF-8-MAC UTF8-DoCoMo UTF8-KDDI UTF8-MAC UTF8-SoftBank Windows-1250 Windows-1251 Windows-1252 Windows-1253
 Windows-1254 Windows-1255 Windows-1256 Windows-1257 Windows-1258 Windows-31J Windows-874 csWindows31J euc-jp-ms
 eucCN eucJP eucJP-ms eucKR eucTW macCentEuro macCroatian macCyrillic macGreek macIceland macRoman macRomania
 macThai macTurkish macUkraine stateless-ISO-2022-JP stateless-ISO-2022-JP-KDDI `
	wideCharsets = ` CP50220 CP50221 CP65000 IBM037 ISO-2022-JP ISO-2022-JP-2 ISO-2022-JP-KDDI ISO2022-JP ISO2022-JP2
 UCS-2BE UCS-4BE UCS-4LE UTF-16 UTF-16BE UTF-16LE UTF-32 UTF-32BE UTF-32LE UTF-7 ebcdic-cp-us `
)

// readCharset is the text GitLab reads in the body b of a remote file. HTTParty labels
// the body with the charset of the response and converts nothing; it stays ASCII-8BIT when
// the response names none, or one Ruby does not know (utf8, latin1). The loader's
// String#split raises on a body its label makes invalid; Psych then converts the text to
// UTF-8, or reads the bytes as UTF-8 when it cannot (ASCII-8BIT). crash says why the split
// raises, unchecked why the tool does not know what GitLab reads.
func readCharset(e *lock.Entry, b []byte, maxBytes int64) (f *source.Fetched, crash, unchecked string) {
	name := ""
	if e.Charset != nil {
		name = *e.Charset
	}
	known := func(list string) bool {
		return !strings.ContainsAny(name, " \n") && strings.Contains(strings.ToLower(strings.ReplaceAll(list, "\n", " ")), " "+strings.ToLower(name)+" ")
	}
	const notReproduced = "the server sent it with the charset %s, which the tool does not read%s"
	switch {
	case e.CharsetUnknown(b):
		return nil, "", "the file is not all ASCII, and " + lock.FileName + " does not hold the charset the server sent it with, which decides how GitLab reads it; run gitlab-ci-tool lock --allow-network"
	case name != "" && known(wideCharsets):
		return nil, "", fmt.Sprintf(notReproduced, name, "")
	case lock.ASCII(b):
		return &source.Fetched{Bytes: b}, "", ""
	case name != "" && known(otherCharsets):
		return nil, "", fmt.Sprintf(notReproduced, name, " in a file that is not all ASCII")
	case name != "" && known(" UTF-8 CP65001 "):
		if !utf8.Valid(b) {
			return nil, "a remote file served as UTF-8 that is not valid UTF-8", ""
		}
		return &source.Fetched{Bytes: b}, "", ""
	case name != "" && known(" US-ASCII ASCII ANSI_X3.4-1968 646 "):
		return nil, "a remote file served as US-ASCII that holds other bytes", ""
	case name != "" && known(" ISO-8859-1 ISO8859-1 "):
		text := make([]byte, 0, len(b)+len(b)/8)
		for _, c := range b {
			text = utf8.AppendRune(text, rune(c))
		}
		if int64(len(text)) > maxBytes {
			// GitLab applies max_yaml_size_bytes to the bytes served, the loader here to text.
			return nil, "", fmt.Sprintf("the file is more than %d bytes long once converted from %s to UTF-8, which the tool does not read", maxBytes, name)
		}
		return &source.Fetched{Bytes: text, Raw: b}, "", ""
	}
	return &source.Fetched{Bytes: b, Binary: true}, "", "" // none, ASCII-8BIT, or not known to Ruby
}
