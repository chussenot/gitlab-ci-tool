package diag

import "github.com/chussenot/gitlab-ci-tool/internal/prov"

// The registered codes. Each constant names one distinct condition; several
// conditions may share one GitLab message (GitLab says "does not exist" for a
// missing file, a directory and a path that escapes the repository), but never
// one code. Add a code by appending a constant and a registry entry with the
// next free number of its family, then run `mise run diag-docs`; never reuse
// or renumber one (retire it instead: Info.Retired).
//
// GitLab messages are quoted from docs/explanation/research/includes.md §8,
// processing-pipeline.md §3.3 and yaml-and-interpolation.md §A8 and §B2.
const (
	// YAMLSyntax: libyaml rejected the text (Psych::SyntaxError).
	YAMLSyntax Code = "YAML001"
	// YAMLInvalidFormat: the content is not a mapping, or looks like HTML.
	YAMLInvalidFormat Code = "YAML002"
	// YAMLRawSize: a document chunk exceeds max_yaml_size_bytes.
	YAMLRawSize Code = "YAML003"
	// YAMLParsedSize: the parsed value's Ruby memory size exceeds
	// max_yaml_size_bytes.
	YAMLParsedSize Code = "YAML004"
	// YAMLDepth: the parsed value nests deeper than max_yaml_depth.
	YAMLDepth Code = "YAML005"
	// YAMLUnspecifiedClass: an explicit tag Psych's safe_load refuses.
	YAMLUnspecifiedClass Code = "YAML006"
	// YAMLUnknownAlias: an alias names an anchor not defined before it.
	YAMLUnknownAlias Code = "YAML007"
	// YAMLInvalidSyntax: Psych raised ArgumentError while building values.
	YAMLInvalidSyntax Code = "YAML008"
	// YAMLTagDirectives: retired; GitLab 19.7.0 has no limit on %TAG directives.
	YAMLTagDirectives Code = "YAML009"
	// YAMLInvalidUTF8: the content is not valid UTF-8.
	YAMLInvalidUTF8 Code = "YAML010"

	// SRCNotFound: no file at the location.
	SRCNotFound Code = "SRC001"
	// SRCEscapesRoot: the location leads outside the repository root.
	SRCEscapesRoot Code = "SRC002"
	// SRCNotRegular: the location names a directory or another non-file.
	SRCNotRegular Code = "SRC003"
	// SRCRead: the file exists but could not be read.
	SRCRead Code = "SRC004"
	// SRCEmpty: the file is empty or blank.
	SRCEmpty Code = "SRC005"
	// SRCNotCanonical: the location has "." or empty path components, which
	// a git tree lookup does not resolve.
	SRCNotCanonical Code = "SRC006"

	// INCInvalidEntry: an include entry is neither a hash nor a string.
	INCInvalidEntry Code = "INC001"
	// INCNoSubkey: an include hash has none of the location subkeys.
	INCNoSubkey Code = "INC002"
	// INCManySubkeys: an include hash has more than one location subkey.
	INCManySubkeys Code = "INC003"
	// INCMaxIncludes: more includes than ci_max_includes.
	INCMaxIncludes Code = "INC004"
	// INCTotalSize: the included content of one include list is too big.
	INCTotalSize Code = "INC005"
	// INCLocationNotString: the location value is not a string.
	INCLocationNotString Code = "INC006"
	// INCNotYAMLExtension: the location's file name does not end in .yml or
	// .yaml.
	INCNotYAMLExtension Code = "INC007"
	// INCNoConfiguration: the included file parsed to an empty configuration.
	INCNoConfiguration Code = "INC008"

	// EXTUnknownBase: extends names a key that does not exist.
	EXTUnknownBase Code = "EXT001"
	// EXTInvalidBase: extends names a key whose value is not a hash.
	EXTInvalidBase Code = "EXT002"
	// EXTTooDeep: an entry with extends has more than 10 ancestors (a chain of 12 extends).
	EXTTooDeep Code = "EXT003"
	// EXTCircular: an extends chain loops through several jobs.
	EXTCircular Code = "EXT004"
	// EXTSelf: a job extends itself.
	EXTSelf Code = "EXT005"

	// REFNotFound: a !reference path leads nowhere.
	REFNotFound Code = "REF001"
	// REFInvalid: a !reference tag is not a non-empty sequence of strings.
	REFInvalid Code = "REF002"
	// REFCircular: a !reference chain loops.
	REFCircular Code = "REF003"
	// REFTooDeep: a !reference chain is deeper than the tool follows.
	REFTooDeep Code = "REF004"

	// LINTDuplicateKey: a mapping repeats a key.
	LINTDuplicateKey Code = "LINT001"
	// LINTInterpolationWithoutHeader: $[[ ]] in a file without a spec: header.
	LINTInterpolationWithoutHeader Code = "LINT002"
	// LINTOverridden: a value is replaced by a later definition.
	LINTOverridden Code = "LINT003"
	// LINTIgnoredDocument: a YAML document GitLab silently drops.
	LINTIgnoredDocument Code = "LINT004"
	// LINTSymlink: an included file is a symbolic link.
	LINTSymlink Code = "LINT005"
	// LINTIncludeCycle: a file includes itself, directly or not.
	LINTIncludeCycle Code = "LINT006"
	// LINTDuplicateInclude: the same file is included more than once.
	LINTDuplicateInclude Code = "LINT007"

	// TOOLUnsupported: a feature the tool does not implement yet.
	TOOLUnsupported Code = "TOOL001"
	// TOOLInternal: a bug in the tool.
	TOOLInternal Code = "TOOL002"
)

// registry is the code table. Order is irrelevant (Codes sorts); keep it by
// family then number for readers.
var registry = []Info{
	// YAML: stage 1, load. GitLab raises on the first and stops.
	{
		Code: YAMLSyntax, Name: "YAMLSyntax", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "YAML syntax error",
		Description: "libyaml rejected the text. GitLab reports Psych's message, whose line and column are relative to the document chunk MultiDocYaml split off and come from libyaml's context mark when there is one. Messages are compared by category and position, not wording.",
		GitLab:      "(<file>): <problem> <context> at line <line> column <column>",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:36-46",
	},
	{
		Code: YAMLInvalidFormat, Name: "YAMLInvalidFormat", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid configuration format",
		Description: "The content is a sequence or a scalar instead of a mapping, or a syntax error occurred in text that looks like HTML (`<!doctype html` or `<html` in its first 512 characters).",
		GitLab:      "Invalid configuration format",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:55",
	},
	{
		Code: YAMLRawSize, Name: "YAMLRawSize", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "YAML text too big",
		Description: "A document chunk is larger than `max_yaml_size_bytes` (2 MiB by default). The header and the content chunk are checked separately.",
		GitLab:      "The provided YAML is too big",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:87-89",
	},
	{
		Code: YAMLParsedSize, Name: "YAMLParsedSize", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Parsed YAML too big",
		Description: "The Ruby memory size of the parsed value (`ObjectSpace.memsize_of`, aliases counted at every occurrence) exceeds `max_yaml_size_bytes`. The tool estimates Ruby's sizes, so this check is approximate near the limit.",
		GitLab:      "The parsed YAML is too big",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:91-97",
	},
	{
		Code: YAMLDepth, Name: "YAMLDepth", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Parsed YAML too deep",
		Description: "The parsed value nests deeper than `max_yaml_depth` (100, the root container counting as 1). GitLab reports it with the same message as the size limit.",
		GitLab:      "The parsed YAML is too big",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:91-97",
	},
	{
		Code: YAMLUnspecifiedClass, Name: "YAMLUnspecifiedClass", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Tag of a class GitLab does not load",
		Description: "An explicit tag (or an implicit timestamp) resolves to a Ruby class that `safe_load` does not permit, such as `!ruby/object` or a `Date`.",
		GitLab:      "Tried to load unspecified class: <class>",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:36-46",
	},
	{
		Code: YAMLUnknownAlias, Name: "YAMLUnknownAlias", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Alias to an unknown anchor",
		Description: "An alias names an anchor that is not defined before it in the document. Anchors on `!reference` sequences are never registered, so aliasing one fails too.",
		GitLab:      "An alias referenced an unknown anchor: <anchor>",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:36-46",
	},
	{
		Code: YAMLInvalidSyntax, Name: "YAMLInvalidSyntax", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid YAML syntax",
		Description: "Psych raised an ArgumentError while building a value (for example `!!omap` or `0x_`).",
		GitLab:      "Invalid YAML syntax",
		Upstream:    "lib/gitlab/config/loader/yaml.rb:36-46",
	},
	{
		Code: YAMLTagDirectives, Name: "YAMLTagDirectives", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Too many %TAG directives",
		Description: "Retired, never emitted: it described a limit of 100 `%TAG` directives that GitLab 19.7.0 does not patch into Psych's parser.",
		Retired:     true,
	},
	{
		Code: YAMLInvalidUTF8, Name: "YAMLInvalidUTF8", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Content is not valid UTF-8",
		Description: "The content contains bytes that are not valid UTF-8. GitLab's loader does not rescue the resulting error, so what a user sees is not established: the tool reports the condition without a GitLab message, and the analysis is incomplete.",
		Upstream:    "lib/gitlab/config/loader/multi_doc_yaml.rb",
		Incomplete:  true,
	},

	// SRC: fetching a document, in the include stage. The include stage sets
	// the GitLab message, which depends on the include type and location.
	{
		Code: SRCNotFound, Name: "SRCNotFound", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "File not found",
		Description: "No file exists at the location, relative to the repository root.",
		GitLab:      "Local file `<location>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:48",
	},
	{
		Code: SRCEscapesRoot, Name: "SRCEscapesRoot", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Path leaves the repository",
		Description: "The location has `..` components. A git tree lookup does not resolve them, so GitLab finds no file; the tool never reads outside the root.",
		GitLab:      "Local file `<location>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:48",
	},
	{
		Code: SRCNotRegular, Name: "SRCNotRegular", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Not a regular file",
		Description: "The location names a directory or another non-file. Gitaly returns no blob for it, so GitLab finds no file.",
		GitLab:      "Local file `<location>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:48",
	},
	{
		Code: SRCRead, Name: "SRCRead", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "File could not be read",
		Description: "The file exists but reading it failed (permissions, I/O error). GitLab has no counterpart; the analysis is incomplete from this point.",
		Incomplete:  true,
	},
	{
		Code: SRCEmpty, Name: "SRCEmpty", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "File is empty",
		Description: "The file is empty or contains only whitespace.",
		GitLab:      "Local file `<location>` is empty!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:50",
	},
	{
		Code: SRCNotCanonical, Name: "SRCNotCanonical", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Path not in canonical form",
		Description: "The location has `.` or empty components (`./a.yml`, `ci//a.yml`, a trailing `/`). GitLab strips leading slashes only and looks the rest up in the git tree as written, where such components do not resolve, so it finds no file even when the working tree has one.",
		GitLab:      "Local file `<location>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:13-18",
	},

	// INC: stage 2. GitLab raises the first error of the first invalid file.
	{
		Code: INCInvalidEntry, Name: "INCInvalidEntry", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:    "Include entry is neither a hash nor a string",
		GitLab:   "Each include must be a hash or a string",
		Upstream: "lib/gitlab/ci/config/external/mapper/normalizer.rb:31",
	},
	{
		Code: INCNoSubkey, Name: "INCNoSubkey", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:    "Include entry has no location subkey",
		GitLab:   "`<entry as JSON>` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component`",
		Upstream: "lib/gitlab/ci/config/external/mapper/matcher.rb:23-25",
	},
	{
		Code: INCManySubkeys, Name: "INCManySubkeys", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:    "Include entry has several location subkeys",
		GitLab:   "Each include must use only one of: `local`, `project`, `remote`, `template`, `artifact`, `component`",
		Upstream: "lib/gitlab/ci/config/external/mapper/matcher.rb:27-28",
	},
	{
		Code: INCMaxIncludes, Name: "INCMaxIncludes", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Too many includes",
		Description: "The whole include tree, duplicates and header includes counted, has more entries than `ci_max_includes` (150 by default). There is no other depth limit, so an include cycle ends here.",
		GitLab:      "Maximum of <max> nested includes are allowed!",
		Upstream:    "lib/gitlab/ci/config/external/mapper/verifier.rb:62",
	},
	{
		Code: INCTotalSize, Name: "INCTotalSize", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included content too big",
		Description: "The Ruby memory size of the files of one include list exceeds `ci_max_total_yaml_size_bytes`. GitLab resets the total for every nested list, so the limit applies per list, not to the whole tree.",
		GitLab:      "Total size of combined CI/CD configuration is too big",
		Upstream:    "lib/gitlab/ci/config/external/mapper/verifier.rb:72",
	},
	{
		Code: INCLocationNotString, Name: "INCLocationNotString", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:    "Include location is not a string",
		GitLab:   "Included file `<location>` needs to be a string",
		Upstream: "lib/gitlab/ci/config/external/file/base.rb:95",
	},
	{
		Code: INCNotYAMLExtension, Name: "INCNotYAMLExtension", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included file is not a .yml or .yaml file",
		Description: "The location's base name does not match `/.+\\.(yml|yaml)$/i`.",
		GitLab:      "Included file `<location>` does not have YAML extension!",
		Upstream:    "lib/gitlab/ci/config/external/file/base.rb:97",
	},
	{
		Code: INCNoConfiguration, Name: "INCNoConfiguration", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included file has no configuration",
		Description: "The included file parsed to an empty mapping (only comments, an empty document, `false`, `{}`).",
		GitLab:      "Included file `<location>` contains no configuration!",
		Upstream:    "lib/gitlab/ci/config/external/file/base.rb:238",
	},

	// EXT: stage 3. GitLab raises on the first and stops.
	{
		Code: EXTUnknownBase, Name: "EXTUnknownBase", Severity: SeverityError, Stage: prov.StageExtended,
		Title:    "extends names an unknown key",
		GitLab:   "<key>: unknown keys in `extends` (<list>)",
		Upstream: "lib/gitlab/ci/config/extendable/entry.rb",
	},
	{
		Code: EXTInvalidBase, Name: "EXTInvalidBase", Severity: SeverityError, Stage: prov.StageExtended,
		Title:    "extends names a key that is not a hash",
		GitLab:   "<key>: invalid base hashes in `extends` (<list>)",
		Upstream: "lib/gitlab/ci/config/extendable/entry.rb",
	},
	{
		Code: EXTTooDeep, Name: "EXTTooDeep", Severity: SeverityError, Stage: prov.StageExtended,
		Title:       "extends chain too deep",
		Description: "An entry with `extends` has more than 10 ancestors (`ancestors.count > 10`): a chain of 11 `extends` is accepted, 12 is rejected.",
		GitLab:      "<key>: nesting too deep in `extends`",
		Upstream:    "lib/gitlab/ci/config/extendable/entry.rb:14",
	},
	{
		Code: EXTCircular, Name: "EXTCircular", Severity: SeverityError, Stage: prov.StageExtended,
		Title:    "Circular extends chain",
		GitLab:   "<key>: circular dependency detected in `extends`",
		Upstream: "lib/gitlab/ci/config/extendable/entry.rb",
	},
	{
		Code: EXTSelf, Name: "EXTSelf", Severity: SeverityError, Stage: prov.StageExtended,
		Title:       "Job extends itself",
		Description: "A job lists its own name in `extends`. GitLab reports it as a circular dependency; the tool names the simpler cause.",
		GitLab:      "<key>: circular dependency detected in `extends`",
		Upstream:    "lib/gitlab/ci/config/extendable/entry.rb",
	},

	// REF: stage 4. GitLab raises on the first and stops.
	{
		Code: REFNotFound, Name: "REFNotFound", Severity: SeverityError, Stage: prov.StageReferenced,
		Title:       "!reference path not found",
		Description: "The path leads to a missing key, a null value, through a scalar, a sequence (indexes are not supported) or another `!reference`.",
		GitLab:      "!reference <path as Ruby inspect> could not be found",
		Upstream:    "lib/gitlab/ci/config/yaml/tags/reference.rb:45",
	},
	{
		Code: REFInvalid, Name: "REFInvalid", Severity: SeverityError, Stage: prov.StageReferenced,
		Title:       "Invalid !reference tag",
		Description: "The tag is not on a non-empty sequence of strings (a scalar, a mapping, an empty or bare tag, a non-string item).",
		GitLab:      "!reference <value as Ruby inspect> is not valid",
		Upstream:    "lib/gitlab/ci/config/yaml/tags/base.rb:65",
	},
	{
		Code: REFCircular, Name: "REFCircular", Severity: SeverityError, Stage: prov.StageReferenced,
		Title:    "Circular !reference chain",
		GitLab:   "!reference <path as Ruby inspect> is part of a circular chain",
		Upstream: "lib/gitlab/ci/config/yaml/tags/base.rb:61",
	},
	{
		Code: REFTooDeep, Name: "REFTooDeep", Severity: SeverityError, Stage: prov.StageReferenced,
		Title:       "!reference chain too deep",
		Description: "A chain of references to references is deeper than the tool follows. The research found no GitLab depth limit besides cycle detection, so GitLab reports nothing; the tool stops to protect itself and the analysis is incomplete.",
		Incomplete:  true,
	},

	// LINT: extended view only.
	{
		Code: LINTDuplicateKey, Name: "LINTDuplicateKey", Severity: SeverityWarning,
		Title:       "Duplicate key",
		Description: "A mapping repeats a key (including `a:` and `:a:`, which collide after symbolisation). GitLab keeps the last value at the first key's position, silently.",
	},
	{
		Code: LINTInterpolationWithoutHeader, Name: "LINTInterpolationWithoutHeader", Severity: SeverityWarning,
		Title:       "`$[[ ]]` in a file without a `spec:` header",
		Description: "Without a header GitLab does not interpolate, so the block stays literal text.",
	},
	{
		Code: LINTOverridden, Name: "LINTOverridden", Severity: SeverityInfo,
		Title:       "Value overridden",
		Description: "A value written in one place is replaced by a later definition (a later include, the including file, an extends child).",
	},
	{
		Code: LINTIgnoredDocument, Name: "LINTIgnoredDocument", Severity: SeverityWarning,
		Title:       "YAML document ignored",
		Description: "GitLab splits a file on `---` lines into at most a header and a content document: without a header only the first document is used, with one only the last, and text after the third piece is not even parsed. The ignored text is reported here.",
	},
	{
		Code: LINTSymlink, Name: "LINTSymlink", Severity: SeverityWarning,
		Title:       "Included file is a symbolic link",
		Description: "GitLab reads files from the git tree, where a symbolic link is a blob holding the link's target path, so the content is that path, not the target's content.",
	},
	{
		Code: LINTIncludeCycle, Name: "LINTIncludeCycle", Severity: SeverityWarning,
		Title:       "Include cycle",
		Description: "A file includes itself, directly or through other files. GitLab has no cycle detection: it expands the cycle until the include limit.",
	},
	{
		Code: LINTDuplicateInclude, Name: "LINTDuplicateInclude", Severity: SeverityInfo,
		Title:       "File included more than once",
		Description: "GitLab does not de-duplicate includes: the file is merged again and every inclusion counts towards the include limit.",
	},

	// TOOL: the tool itself.
	{
		Code: TOOLUnsupported, Name: "TOOLUnsupported", Severity: SeverityWarning,
		Title:       "Unsupported feature",
		Description: "The configuration uses a feature the tool does not implement yet (its id is a feature of the compatibility matrix). The analysis is incomplete from this point: later diagnostics are uncertain and `check` exits 2 unless a certain error makes it 1.",
		Incomplete:  true,
	},
	{
		Code: TOOLInternal, Name: "TOOLInternal", Severity: SeverityError,
		Title:       "Internal error",
		Description: "A bug in the tool. `check` exits 3.",
	},
}
