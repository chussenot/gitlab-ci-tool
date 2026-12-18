package untrusted

// re2Groups are the names `\p{Name}` accepts in the RE2 GitLab runs: libre2
// 2025-11-05, bundled by the re2 gem 2.29.0 of the GitLab 19.7 Gemfile.lock.
// Go's regexp/syntax accepts more (newer scripts, aliases such as `Letter`,
// names in any case), so the list is data and not Go's unicode tables.
//
// How it was produced: every name of Go's unicode.Categories, Scripts,
// Properties, CategoryAliases, FoldCategory and FoldScript, plus every
// identifier-like string of the gem's re2.so (`strings`), was compiled as
// `\p{Name}` with RE2::Regexp.new(..., log_errors: false) under the oracle's
// Ruby and bundle; these 200 are the ones whose `ok?` is true. None of them is
// refused by Go. TestRE2Differential probes the list again.
var re2Groups = map[string]bool{
	"Adlam": true, "Ahom": true, "Anatolian_Hieroglyphs": true, "Any": true,
	"Arabic": true, "Armenian": true, "Avestan": true, "Balinese": true,
	"Bamum": true, "Bassa_Vah": true, "Batak": true, "Bengali": true,
	"Bhaiksuki": true, "Bopomofo": true, "Brahmi": true, "Braille": true,
	"Buginese": true, "Buhid": true, "C": true, "Canadian_Aboriginal": true,
	"Carian": true, "Caucasian_Albanian": true, "Cc": true, "Cf": true,
	"Chakma": true, "Cham": true, "Cherokee": true, "Chorasmian": true,
	"Co": true, "Common": true, "Coptic": true, "Cs": true,
	"Cuneiform": true, "Cypriot": true, "Cypro_Minoan": true, "Cyrillic": true,
	"Deseret": true, "Devanagari": true, "Dives_Akuru": true, "Dogra": true,
	"Duployan": true, "Egyptian_Hieroglyphs": true, "Elbasan": true, "Elymaic": true,
	"Ethiopic": true, "Georgian": true, "Glagolitic": true, "Gothic": true,
	"Grantha": true, "Greek": true, "Gujarati": true, "Gunjala_Gondi": true,
	"Gurmukhi": true, "Han": true, "Hangul": true, "Hanifi_Rohingya": true,
	"Hanunoo": true, "Hatran": true, "Hebrew": true, "Hiragana": true,
	"Imperial_Aramaic": true, "Inherited": true, "Inscriptional_Pahlavi": true, "Inscriptional_Parthian": true,
	"Javanese": true, "Kaithi": true, "Kannada": true, "Katakana": true,
	"Kawi": true, "Kayah_Li": true, "Kharoshthi": true, "Khitan_Small_Script": true,
	"Khmer": true, "Khojki": true, "Khudawadi": true, "L": true,
	"Lao": true, "Latin": true, "Lepcha": true, "Limbu": true,
	"Linear_A": true, "Linear_B": true, "Lisu": true, "Ll": true,
	"Lm": true, "Lo": true, "Lt": true, "Lu": true,
	"Lycian": true, "Lydian": true, "M": true, "Mahajani": true,
	"Makasar": true, "Malayalam": true, "Mandaic": true, "Manichaean": true,
	"Marchen": true, "Masaram_Gondi": true, "Mc": true, "Me": true,
	"Medefaidrin": true, "Meetei_Mayek": true, "Mende_Kikakui": true, "Meroitic_Cursive": true,
	"Meroitic_Hieroglyphs": true, "Miao": true, "Mn": true, "Modi": true,
	"Mongolian": true, "Mro": true, "Multani": true, "Myanmar": true,
	"N": true, "Nabataean": true, "Nag_Mundari": true, "Nandinagari": true,
	"Nd": true, "New_Tai_Lue": true, "Newa": true, "Nko": true,
	"Nl": true, "No": true, "Nushu": true, "Nyiakeng_Puachue_Hmong": true,
	"Ogham": true, "Ol_Chiki": true, "Old_Hungarian": true, "Old_Italic": true,
	"Old_North_Arabian": true, "Old_Permic": true, "Old_Persian": true, "Old_Sogdian": true,
	"Old_South_Arabian": true, "Old_Turkic": true, "Old_Uyghur": true, "Oriya": true,
	"Osage": true, "Osmanya": true, "P": true, "Pahawh_Hmong": true,
	"Palmyrene": true, "Pau_Cin_Hau": true, "Pc": true, "Pd": true,
	"Pe": true, "Pf": true, "Phags_Pa": true, "Phoenician": true,
	"Pi": true, "Po": true, "Ps": true, "Psalter_Pahlavi": true,
	"Rejang": true, "Runic": true, "S": true, "Samaritan": true,
	"Saurashtra": true, "Sc": true, "Sharada": true, "Shavian": true,
	"Siddham": true, "SignWriting": true, "Sinhala": true, "Sk": true,
	"Sm": true, "So": true, "Sogdian": true, "Sora_Sompeng": true,
	"Soyombo": true, "Sundanese": true, "Syloti_Nagri": true, "Syriac": true,
	"Tagalog": true, "Tagbanwa": true, "Tai_Le": true, "Tai_Tham": true,
	"Tai_Viet": true, "Takri": true, "Tamil": true, "Tangsa": true,
	"Tangut": true, "Telugu": true, "Thaana": true, "Thai": true,
	"Tibetan": true, "Tifinagh": true, "Tirhuta": true, "Toto": true,
	"Ugaritic": true, "Vai": true, "Vithkuqi": true, "Wancho": true,
	"Warang_Citi": true, "Yezidi": true, "Yi": true, "Z": true,
	"Zanabazar_Square": true, "Zl": true, "Zp": true, "Zs": true,
}
