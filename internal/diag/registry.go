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

	// YAMLBinaryJoin: GitLab joins a non-ASCII !!binary string and other
	// non-ASCII text in one string, or lowercases a message whose !!binary
	// string is not valid UTF-8, and crashes. Any stage may emit it.
	YAMLBinaryJoin Code = "YAML011"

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
	// SRCNotLocked: an external request has no entry in the lockfile.
	SRCNotLocked Code = "SRC007"
	// SRCLockObject: a lock entry's store object is missing or does not
	// match the entry's digest.
	SRCLockObject Code = "SRC008"
	// SRCLockStale: the lockfile was resolved for another GitLab pin or
	// context, or a template entry no longer matches the bundle.
	SRCLockStale Code = "SRC009"
	// SRCLockStaleRefused: --locked refuses a stale lockfile.
	SRCLockStaleRefused Code = "SRC010"
	// SRCLockUnused: a lock entry no request of the analysis used.
	SRCLockUnused Code = "SRC011"
	// SRCNetworkDisabled: lock needs the network for a request and
	// --allow-network was not given.
	SRCNetworkDisabled Code = "SRC012"
	// SRCFetch: lock could not resolve a request: a transient failure or a
	// fetch the http and gitlab sources refuse.
	SRCFetch Code = "SRC013"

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
	// INCTemplateLocation: a template location does not end in .gitlab-ci.yml.
	INCTemplateLocation Code = "INC009"
	// INCNoProject: a local include inside a file that has no project
	// (a template or remote file).
	INCNoProject Code = "INC010"
	// INCProjectNotFound: a project include names a project that does not
	// exist or whose code the user may not read.
	INCProjectNotFound Code = "INC011"
	// INCProjectRef: a project include names a ref the project does not have.
	INCProjectRef Code = "INC012"
	// INCProjectFile: a project include names a file absent at the ref.
	INCProjectFile Code = "INC013"
	// INCProjectFileEmpty: a project include names a blank file.
	INCProjectFileEmpty Code = "INC014"
	// INCRemoteAddress: a remote include's location is not a URL GitLab
	// fetches.
	INCRemoteAddress Code = "INC015"
	// INCRemoteHTTP: a remote include's server answered a 4xx status.
	INCRemoteHTTP Code = "INC016"
	// INCRemoteEmpty: a remote include's server answered an empty body.
	INCRemoteEmpty Code = "INC017"
	// INCRemoteIntegrity: a remote include's body does not match its
	// integrity hash.
	INCRemoteIntegrity Code = "INC018"
	// INCComponentNoProject: a component include inside a file that has no
	// project (a template or remote file).
	INCComponentNoProject Code = "INC019"
	// INCComponent: a component address did not resolve to a template.
	INCComponent Code = "INC020"
	// INCArtifact: an artifact include outside a child pipeline.
	INCArtifact Code = "INC021"
	// INCTemplatePath: a template name fails GitLab's path check, which
	// raises past the configuration code.
	INCTemplatePath Code = "INC022"
	// INCRemoteScheme: GitLab's HTTP client does not support the scheme of a
	// remote include's URL.
	INCRemoteScheme Code = "INC023"
	// INCRemoteBlocked: GitLab's URL blocker refuses a remote include's URL.
	INCRemoteBlocked Code = "INC024"
	// INCComponentSpecInclude: a component file's header has spec:include.
	INCComponentSpecInclude Code = "INC025"
	// INCRulesParse: a clause of include:rules raises GitLab's ParseError.
	INCRulesParse Code = "INC026"
	// INCRemoteURI: GitLab's HTTP client crashes on a remote include's URL.
	INCRemoteURI Code = "INC027"
	// INCTimeout: GitLab passes its time limit on fetching the configuration.
	INCTimeout Code = "INC028"
	// INCNullByte: GitLab crashes on an include location that holds a null byte.
	INCNullByte Code = "INC029"
	// INCNullRule: GitLab crashes on a null rule of `include:rules`.
	INCNullRule Code = "INC030"
	// INCRemoteCharset: GitLab crashes on the bytes of a remote file.
	INCRemoteCharset Code = "INC031"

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
	// LINTUnsetVariables: variables read by include locations, rules or
	// expand_vars are not set in the evaluation context.
	LINTUnsetVariables Code = "LINT008"
	// LINTRemoteCache: a remote include's cache: has no effect offline.
	LINTRemoteCache Code = "LINT009"
	// LINTFloatingComponent: a locked component reference can resolve to
	// another commit later.
	LINTFloatingComponent Code = "LINT010"

	// INPHeader: the `spec:` header is invalid.
	INPHeader Code = "INP001"
	// INPInputsNotHash: the inputs given to a file are not a hash.
	INPInputsNotHash Code = "INP002"
	// INPInputsWithoutHeader: inputs are given to a file without a `spec:` header.
	INPInputsWithoutHeader Code = "INP003"
	// INPInputSpec: an input has an unknown `type:`.
	INPInputSpec Code = "INP004"
	// INPInputRequired: an input without a default is given no value.
	INPInputRequired Code = "INP005"
	// INPInputType: an input's value does not have the input's type.
	INPInputType Code = "INP006"
	// INPInputOptions: an input's value is not one of its options, or its
	// type takes no options.
	INPInputOptions Code = "INP007"
	// INPInputRegex: an input's value does not match its regex, the regex is
	// invalid, or its type takes no regex.
	INPInputRegex Code = "INP008"
	// INPUnknownInputs: values are given for inputs the header does not declare.
	INPUnknownInputs Code = "INP009"
	// INPAccess: a `$[[ ]]` block reads something that does not exist.
	INPAccess Code = "INP010"
	// INPFunction: a `$[[ ]]` block's function is unknown or fails.
	INPFunction Code = "INP011"
	// INPTooManyBlocks: a file has more than 10 000 distinct `$[[ ]]` blocks.
	INPTooManyBlocks Code = "INP012"
	// INPConfigTooLarge: interpolation visits more than 500 000 values.
	INPConfigTooLarge Code = "INP013"
	// INPNodeTooLarge: a string of a file to interpolate is over 1 MiB.
	INPNodeTooLarge Code = "INP014"
	// INPHeaderInclude: a file of the header's `spec:include` fails.
	INPHeaderInclude Code = "INP015"
	// INPDuplicateInputs: an input is declared more than once across the
	// `spec:include` files and `spec:inputs`.
	INPDuplicateInputs Code = "INP016"
	// INPOptionsCrash: GitLab crashes on the `options` of a `spec:inputs` input.
	INPOptionsCrash Code = "INP017"

	// KEYUnknownKeys: an entry has keys it does not allow (allowed_keys).
	KEYUnknownKeys Code = "KEY001"
	// KEYDisallowedKeys: an entry has keys a condition forbids (disallowed_keys).
	KEYDisallowedKeys Code = "KEY002"
	// KEYRequiredKeys: an entry lacks keys it requires (required_keys).
	KEYRequiredKeys Code = "KEY003"
	// KEYOneOfKeys: an entry has none or several of a set of keys (only_one_of_keys).
	KEYOneOfKeys Code = "KEY004"
	// KEYExclusiveKeys: an entry has keys that exclude each other (mutually_exclusive_keys).
	KEYExclusiveKeys Code = "KEY005"
	// KEYUnknownValue: a value is not one of the allowed values.
	KEYUnknownValue Code = "KEY006"
	// KEYType: a value has the wrong type or shape.
	KEYType Code = "KEY007"
	// KEYBlank: a required value is blank (presence).
	KEYBlank Code = "KEY008"
	// KEYPresent: a value that must be blank is not (absence).
	KEYPresent Code = "KEY009"
	// KEYFormat: a value does not have the required format.
	KEYFormat Code = "KEY010"
	// KEYLength: a value is too long or too short (length).
	KEYLength Code = "KEY011"
	// KEYNumber: a value is not a number in range (numericality).
	KEYNumber Code = "KEY012"
	// KEYDuration: a value is not a duration, or exceeds a limit.
	KEYDuration Code = "KEY013"
	// KEYInvalid: an entry-specific check failed.
	KEYInvalid Code = "KEY014"
	// KEYUnknownShape: a value has none of the shapes an entry accepts.
	KEYUnknownShape Code = "KEY015"
	// KEYWarning: an entry warns.
	KEYWarning Code = "KEY016"
	// KEYInheritConflict: a key is set both at the top level and in default:.
	KEYInheritConflict Code = "KEY017"
	// KEYReleaseCrash: GitLab crashes on the value of a `release`.
	KEYReleaseCrash Code = "KEY018"
	// KEYInputOptionsCrash: GitLab crashes on the `options` of a job input.
	KEYInputOptionsCrash Code = "KEY019"

	// NRMMatrixVariable: a `$[[ matrix.NAME ]]` in needs names no variable of the job's matrix.
	NRMMatrixVariable Code = "NRM001"

	// LOGStageUndefined: a job's stage is not one of the stages.
	LOGStageUndefined Code = "LOG001"
	// LOGStageReserved: a job's stage is a reserved policy stage (EE).
	LOGStageReserved Code = "LOG002"
	// LOGNeedUndefined: a job needs a job that does not exist.
	LOGNeedUndefined Code = "LOG003"
	// LOGNeedNameTooLong: a needed job's name is longer than 255 characters.
	LOGNeedNameTooLong Code = "LOG004"
	// LOGNeedStageOrder: a needed job is in a later stage, or in none.
	LOGNeedStageOrder Code = "LOG005"
	// LOGNeedDuplicated: a needs list names a job more than once.
	LOGNeedDuplicated Code = "LOG006"
	// LOGOnStopUndefined: an environment's on_stop job does not exist.
	LOGOnStopUndefined Code = "LOG007"
	// LOGOnStopNoEnvironment: the on_stop job has no environment.
	LOGOnStopNoEnvironment Code = "LOG008"
	// LOGOnStopEnvironmentName: the on_stop job's environment has another name.
	LOGOnStopEnvironmentName Code = "LOG009"
	// LOGOnStopAction: the on_stop job's environment does not have action stop.
	LOGOnStopAction Code = "LOG010"
	// LOGSelfNeed: a job needs itself.
	LOGSelfNeed Code = "LOG011"
	// LOGCycle: needs form a cycle of several jobs.
	LOGCycle Code = "LOG012"
	// LOGDependencyUndefined: a job's dependencies name a job that does not exist.
	LOGDependencyUndefined Code = "LOG013"
	// LOGDependencyStageOrder: a job's dependency is in a later stage, or in none.
	LOGDependencyStageOrder Code = "LOG014"
	// LOGPagesPublish: a pages job sets both `publish` and `pages:publish`.
	LOGPagesPublish Code = "LOG015"
	// LOGIdentityUnavailable: a job sets `identity: google_cloud`, which a
	// self-managed instance does not support.
	LOGIdentityUnavailable Code = "LOG016"
	// LOGTriggerJobCrash: GitLab crashes on the `job` of a `trigger:include` item.
	LOGTriggerJobCrash Code = "LOG017"

	// RULParse: a rule of a job raises Clause::ParseError.
	RULParse Code = "RUL001"
	// RULNeedMissing: a created job needs a job that is not created.
	RULNeedMissing Code = "RUL002"
	// RULNeedUnparsed: a created job needs a job whose rules raised.
	RULNeedUnparsed Code = "RUL003"
	// RULTooManyNeeds: a created job has more needs than ci_needs_size_limit.
	RULTooManyNeeds Code = "RUL004"
	// RULVariableExpansion: the variables of a created job refer to each other
	// in a circle, or expand to more than 10 MiB.
	RULVariableExpansion Code = "RUL005"
	// RULNullByte: an attribute of a created job holds a NUL byte.
	RULNullByte Code = "RUL006"
	// RULMissingFact: a decision reads a fact the context does not give. The
	// include stage may emit it too.
	RULMissingFact Code = "RUL007"
	// RULWorkflowParse: a rule of `workflow:rules` raises Clause::ParseError,
	// which GitLab swallows.
	RULWorkflowParse Code = "RUL008"
	// RULVariablesRefused: GitLab refuses the pipeline variables of the context.
	RULVariablesRefused Code = "RUL009"
	// RULEnvironmentNullByte: GitLab crashes on the name of a job's environment.
	RULEnvironmentNullByte Code = "RUL010"

	// TOOLUnsupported: a feature the tool does not implement yet.
	TOOLUnsupported Code = "TOOL001"
	// TOOLInternal: a bug in the tool.
	TOOLInternal Code = "TOOL002"
	// TOOLInjections: what happened to server-side injections.
	TOOLInjections Code = "TOOL003"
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
		Description: "A file is not valid UTF-8, which the tool does not check; the message names the file and the byte offset of the first invalid sequence. The analysis is incomplete and there is no GitLab message. GitLab converts a file of a repository to UTF-8 before it parses it, from an encoding it guesses with the ICU library, which the tool does not reproduce. A remote file is read with the `charset` of its response instead, and never gives this code. Save the file as UTF-8.",
		Upstream:    "lib/gitlab/encoding_helper.rb:20-41",
		Incomplete:  true,
	},
	{
		Code: YAMLBinaryJoin, Name: "YAMLBinaryJoin", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "GitLab crashes on a non-ASCII `!!binary` string in a text it builds",
		Description: "This is a crash of GitLab, not a validation. A non-ASCII `!!binary` string and other non-ASCII text meet in one string that GitLab builds, such as an error message naming both, the errors about inputs joined in one message, the name of an included file before its error, or a job name of `parallel:matrix`, and Ruby raises `Encoding::CompatibilityError`; or an error message holds a `!!binary` string that is not valid UTF-8, and Ruby raises `ArgumentError` when GitLab lowercases it, or `JSON::GeneratorError` when GitLab writes an `include` entry as JSON. Nothing in the configuration code rescues them: pipeline creation fails with this one error, whatever else the configuration holds. Any stage may emit it. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `yaml.tags`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/pipeline/chain/config/process.rb:39",
		Crash:       "yaml.tags",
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
		Description: "The file is empty or contains only ASCII white space and null bytes.",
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
	{
		Code: SRCNotLocked, Name: "SRCNotLocked", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "External include not locked",
		Description: "A `project`, `remote` or `component` include has no entry in `.gitlab-ci-tool.lock`. The analysis never uses the network, so the include is not followed and the result is incomplete; `gitlab-ci-tool lock --allow-network` resolves it.",
		Incomplete:  true,
	},
	{
		Code: SRCLockObject, Name: "SRCLockObject", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Locked content missing or altered",
		Description: "The store object of a lock entry (`.gitlab-ci-tool/store/sha256/<hex>`) is missing, or its bytes do not match the entry's `digest` and `size`. The bytes are never used: the include is not followed and the result is incomplete.",
		Incomplete:  true,
	},
	{
		Code: SRCLockStale, Name: "SRCLockStale", Severity: SeverityWarning, Stage: prov.StageIncluded,
		Title:       "Lockfile is stale",
		Description: "The lockfile was resolved for another pinned GitLab version or another `--context`, or a `template` entry's digest differs from the bundle's. The locked content is still used (templates always come from the bundle); `lock` re-resolves it.",
	},
	{
		Code: SRCLockStaleRefused, Name: "SRCLockStaleRefused", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Stale lockfile refused",
		Description: "With `--locked`, a stale lockfile (see SRC009) is an error: no stale entry is used and the result is incomplete. `lock --locked`, which then writes nothing, also names under this code each entry it leaves on disk that no request can match because of a masked value.",
		Incomplete:  true,
	},
	{
		Code: SRCLockUnused, Name: "SRCLockUnused", Severity: SeverityInfo, Stage: prov.StageIncluded,
		Title:       "Lock entry not used",
		Description: "No request of the analysis used this lock entry, typically because its include was removed. A warning under `--locked`; it never changes the exit code. `lock` prunes it.",
	},
	{
		Code: SRCNetworkDisabled, Name: "SRCNetworkDisabled", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Network disabled",
		Description: "`lock` needs the network to resolve a request that the lockfile does not hold, and `--allow-network` was not given. Nothing is fetched and the request stays unresolved.",
		Incomplete:  true,
	},
	{
		Code: SRCFetch, Name: "SRCFetch", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "External request not resolved",
		Description: "`lock --allow-network` could not resolve a request: a timeout, a connection error, an HTTP 5xx, a body larger than `max_yaml_size_bytes`, a project tree or version list over 2,000 pages, a bundle list over 300, a redirect to another host, a private address without `--allow-private-network`, a GitLab server that is not on a local address with `--insecure-http`, or a token the server refused. Such failures are never locked; the request stays unresolved.",
		Incomplete:  true,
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
	{
		Code: INCTemplateLocation, Name: "INCTemplateLocation", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:    "Template location does not end in .gitlab-ci.yml",
		GitLab:   "Template file `<location>` is not a valid location!",
		Upstream: "lib/gitlab/ci/config/external/file/template.rb:41",
	},
	{
		Code: INCNoProject, Name: "INCNoProject", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Local include in a file without a project",
		Description: "A file included by `template:` or `remote:` has no project, so a `local:` include inside it cannot be read.",
		GitLab:      "Local file `<location>` does not have project!",
		Upstream:    "lib/gitlab/ci/config/external/file/local.rb:42",
	},
	{
		Code: INCProjectNotFound, Name: "INCProjectNotFound", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included project not found or not readable",
		Description: "The lock entry of a `project:` include records that the project does not exist, or that the token's user may not read its code. GitLab says the same for both.",
		GitLab:      "Project `<project>` not found or access denied! Make sure any includes in the pipeline configuration are correctly defined.",
		Upstream:    "lib/gitlab/ci/config/external/file/project.rb:55",
	},
	{
		Code: INCProjectRef, Name: "INCProjectRef", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included project has no such ref",
		Description: "The lock entry of a `project:` include records that `ref:` (`HEAD` when absent) names no commit of the project.",
		GitLab:      "Project `<project>` reference `<ref>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/project.rb:57",
	},
	{
		Code: INCProjectFile, Name: "INCProjectFile", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included project file does not exist",
		Description: "The lock entry of a `project:` include records that the file is absent at the ref.",
		GitLab:      "Project `<project>` file `<file>` does not exist!",
		Upstream:    "lib/gitlab/ci/config/external/file/project.rb:63",
	},
	{
		Code: INCProjectFileEmpty, Name: "INCProjectFileEmpty", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Included project file is empty",
		Description: "The file of a `project:` include is empty or holds only ASCII white space and null bytes.",
		GitLab:      "Project `<project>` file `<file>` is empty!",
		Upstream:    "lib/gitlab/ci/config/external/file/project.rb:65",
	},
	{
		Code: INCRemoteAddress, Name: "INCRemoteAddress", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include is not a valid URL",
		Description: "The location of a `remote:` include is not a URL that GitLab's URL sanitizer accepts: one with the scheme `http`, `https`, `ssh` or `git`, in lower case. The last two then fail with `INC023`.",
		GitLab:      "Remote file `<location>` does not have a valid address!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:58",
	},
	{
		Code: INCRemoteHTTP, Name: "INCRemoteHTTP", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include answered an HTTP error",
		Description: "The lock entry of a `remote:` include records a 4xx status. GitLab does not retry a 4xx, so the message names one attempt.",
		GitLab:      "Remote file `<location>` could not be fetched after 1 attempt because of HTTP code `<code>` error!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:183",
	},
	{
		Code: INCRemoteEmpty, Name: "INCRemoteEmpty", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include answered an empty body",
		Description: "The lock entry of a `remote:` include records an empty response body.",
		GitLab:      "Remote file `<location>` could not be fetched because the response was empty!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:140",
	},
	{
		Code: INCRemoteIntegrity, Name: "INCRemoteIntegrity", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include fails its integrity check",
		Description: "The SHA-256 of the locked body of a `remote:` include differs from its `integrity:`.",
		GitLab:      "Remote file `<location>` failed integrity check!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:245",
	},
	{
		Code: INCComponentNoProject, Name: "INCComponentNoProject", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Component include in a file without a project",
		Description: "A file included by `template:` or `remote:` has no project, so a `component:` include inside it is refused.",
		GitLab:      "Unable to use components outside of a project context",
		Upstream:    "lib/gitlab/ci/config/external/file/component.rb:57",
	},
	{
		Code: INCComponent, Name: "INCComponent", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Component not resolved",
		Description: "The lock entry of a `component:` include records GitLab's failure: an address of another instance, a `~latest` or partial version of a project that is not a catalog resource, or no template at the resolved version (`content not found`).",
		GitLab:      "Component '<address>' - <reason>",
		Upstream:    "lib/gitlab/ci/config/external/file/component.rb:61",
	},
	{
		Code: INCArtifact, Name: "INCArtifact", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Artifact include outside a child pipeline",
		Description: "`artifact:` includes resolve only in a child pipeline triggered with `trigger:include`, which the tool does not analyse.",
		GitLab:      "Including configs from artifacts is only allowed when triggering child pipelines",
		Upstream:    "lib/gitlab/ci/config/external/file/artifact.rb:51",
	},
	{
		Code: INCTemplatePath, Name: "INCTemplatePath", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Template name fails the path check",
		Description: "A `template:` name that, URL-decoded, climbs out of the template directory, holds a newline, was encoded twice or is not valid UTF-8 makes GitLab's path check raise, and nothing in the configuration code rescues it: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the include is reported as not checked (`TOOL001`, `include.template`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/pipeline/chain/config/process.rb:39",
		Crash:       "include.template",
	},
	{
		Code: INCRemoteScheme, Name: "INCRemoteScheme", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include over ssh or git",
		Description: "GitLab's address check accepts the schemes `ssh` and `git`, but its HTTP client requests `http` and `https` URLs only. It refuses the URL three times, without a connection.",
		GitLab:      "Remote file `<location>` could not be fetched after 3 attempts because of HTTP error!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:162",
	},
	{
		Code: INCRemoteBlocked, Name: "INCRemoteBlocked", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Remote include URL is blocked",
		Description: "GitLab refuses the URL before it looks the host up: `Port is invalid` (over 65535), `Hostname or IP address invalid` (an empty host, or one that does not start with a letter or a digit), or `Requests to cloud metadata endpoints are not allowed` (`metadata.google.internal`, `169.254.169.254` and the like). What GitLab blocks after the lookup or by an instance setting, such as `localhost`, is not reported.",
		GitLab:      "Remote file could not be fetched because URL is blocked: <reason>!",
		Upstream:    "lib/gitlab/ci/config/external/file/remote.rb:166",
	},
	{
		Code: INCComponentSpecInclude, Name: "INCComponentSpecInclude", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Component uses `spec:include`",
		Description: "The header of the file a `component:` include names has the key `spec:include`, whatever its value. GitLab refuses the component before it checks the rest of the header or the include's `inputs:`. A file the component includes with `local:` may use `spec:include`.",
		GitLab:      "Component `<address>` cannot use `spec:include`. This keyword is not supported in components",
		Upstream:    "lib/gitlab/ci/config/external/file/component.rb:85",
	},
	{
		Code: INCRulesParse, Name: "INCRulesParse", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "`include:rules` cannot be evaluated",
		Description: "A clause of `include:rules` raises GitLab's parse error: `changes:compare_to` names a ref that does not resolve, which the context says with `null` in `diffs`, or a `regexp`, once its variables are expanded, is longer than 255 characters, repeats an item more than 1000 times or calls a group with `\\g`.",
		GitLab:      "include:rules:changes:compare_to is not a valid ref",
		Upstream:    "lib/gitlab/ci/config/external/rules.rb",
	},
	{
		Code: INCRemoteURI, Name: "INCRemoteURI", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "GitLab crashes on the URL of a remote include",
		Description: "This is a crash of GitLab, not a validation. Its address check accepts the URL of a `remote:` include, but its HTTP client raises a Ruby error that nothing in the configuration code rescues: `URI::InvalidURIError` when the URL has more than 15,000 characters or is not a valid RFC 3986 URI (a space, a character outside ASCII, a stray `%` or bracket, ...), `ArgumentError` when no slash follows `http:` or `https:`. Pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the include is reported as not checked (`TOOL001`, `include.remote`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/pipeline/chain/config/process.rb:39",
		Crash:       "include.remote",
	},
	{
		Code: INCTimeout, Name: "INCTimeout", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "Fetching the configuration takes too long",
		Description: "GitLab gives all the includes of a configuration 30 seconds. Each `remote:` URL over `ssh` or `git` (`INC023`) is tried three times, after waits of 1 and 2 seconds, one include after the other: the tenth passes the limit, and this error replaces every other one. With the feature flag `ci_config_fetch_timeout_override` the limit is 90 seconds, and the thirtieth passes it. An instance can set another limit, of 0 to 60 seconds, with the environment variable `GITLAB_CI_CONFIG_FETCH_TIMEOUT_SECONDS`: the tool cannot know it, and answers for the default. The tool counts only these waits: a slow server can time GitLab out on any configuration, which is not reported.",
		GitLab:      "Request timed out when fetching configuration files.",
		Upstream:    "lib/gitlab/ci/config/external/context.rb:129",
	}, {
		Code: INCNullByte, Name: "INCNullByte", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "GitLab crashes on a null byte in an include location",
		Description: "This is a crash of GitLab, not a validation. The location of an include (any type but `component`) holds a null byte, `\\0` in a double-quoted YAML string, and the check of its extension raises an `ArgumentError` that nothing in the configuration code rescues: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `include.local`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/config/external/file/base.rb:40",
		Crash:       "include.local",
	}, {
		Code: INCNullRule, Name: "INCNullRule", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "GitLab crashes on a null rule of `include:rules`",
		Description: "This is a crash of GitLab, not a validation. An item of an include's `rules` is null (`rules: [null]`, or a `-` with nothing after it), which the validation of the rules accepts, and reading it raises a `NoMethodError` that nothing in the configuration code rescues: pipeline creation fails with this one error, even when a rule before it matches. An error in the rules of the same or an earlier include is reported instead. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `include.rules`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/build/rules/rule.rb:17",
		Crash:       "include.rules",
	}, {
		Code: INCRemoteCharset, Name: "INCRemoteCharset", Severity: SeverityError, Stage: prov.StageIncluded,
		Title:       "GitLab crashes on the bytes of a remote file",
		Description: "This is a crash of GitLab, not a validation. The server sent a `remote:` file with a `charset` its bytes are not valid in (`utf-8` for a file that is not UTF-8, `us-ascii` for one that is not all ASCII), and splitting it into documents raises an `ArgumentError` that nothing in the configuration code rescues: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the include is reported as not checked (`TOOL001`, `include.remote`). Save the file as UTF-8, or correct the server's `Content-Type`.",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/config/loader/multi_doc_yaml.rb:44",
		Crash:       "include.remote",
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
	{
		Code: LINTUnsetVariables, Name: "LINTUnsetVariables", Severity: SeverityInfo,
		Title:       "Variables not set in the context",
		Description: "An include location, an `include:rules` expression or glob, the `expand_vars` interpolation function or, in `simulate`, a rule read variables the `--context` file does not set. GitLab sees the same configuration as unset there: an unknown variable expands to an empty string in a location, is kept as written by `expand_vars` and is null in an expression. One diagnostic lists them all, once for the includes and once for the simulation; the result is the one for the context given, and stays complete.",
	},
	{
		Code: LINTRemoteCache, Name: "LINTRemoteCache", Severity: SeverityInfo,
		Title:       "Remote include cache has no effect offline",
		Description: "`cache:` keeps GitLab from fetching a remote include again for a while. The tool reads the locked body, so the setting changes nothing here; `lock` decides when the body is fetched again.",
	},
	{
		Code: LINTFloatingComponent, Name: "LINTFloatingComponent", Severity: SeverityInfo,
		Title:       "Component reference floats",
		Description: "A component's version is `~latest`, a partial version (`1`, `1.2`), or a branch or tag that resolved as a git ref rather than through a catalog version or a release. GitLab resolves it again on every pipeline, so it can name another commit after `lock` pinned it; the analysis reads the pinned commit, named with the date it was resolved. `lock --update` resolves it again. A full version resolved through the catalog or a release, and a full commit SHA, are not reported (ADR-0013).",
		Upstream:    "lib/gitlab/ci/components/instance_path.rb:55-64",
	},

	// INP: stage 1, per file. GitLab checks the header, then the inputs, then
	// the blocks, stops at the first group that fails and reports its first
	// three messages joined by ", " as the file's one error: the GitLab view
	// holds that joined error on the group's first diagnostic, the extended
	// view one diagnostic per message.
	{
		Code: INPHeader, Name: "INPHeader", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid `spec:` header",
		Description: "The header document fails a check of GitLab's `Header::Root`, `Spec`, `Inputs`, `Input`, `Rules`, `Rule` or `Component` entry: an unknown key, a value of the wrong type, `rules` with `options` or `default`, a rule without a default. The file is not interpolated.",
		GitLab:      "<location> <message>",
		Upstream:    "lib/gitlab/ci/config/interpolation/interpolator.rb:51",
	},
	{
		Code: INPInputsNotHash, Name: "INPInputsNotHash", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "Inputs are not a hash",
		GitLab:   "Given inputs must be a hash",
		Upstream: "lib/gitlab/ci/config/interpolation/interpolator.rb:42",
	},
	{
		Code: INPInputsWithoutHeader, Name: "INPInputsWithoutHeader", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "Inputs given to a file without a header",
		GitLab:   "Given inputs not defined in the `spec` section of the included configuration file",
		Upstream: "lib/gitlab/ci/config/interpolation/interpolator.rb:46",
	},
	{
		Code: INPInputSpec, Name: "INPInputSpec", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Unknown input type",
		Description: "An input's `type:` is none of the four types; with `type: null` no type matches either.",
		GitLab:      "unknown input specification for `<name>` (valid types: array, boolean, number, string)",
		Upstream:    "lib/ci/inputs/builder.rb:95",
	},
	{
		Code: INPInputRequired, Name: "INPInputRequired", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Required input not provided",
		Description: "An input has no `default:` (and no rule with one) and the file is given no value for it.",
		GitLab:      "`<name>` input: required value has not been provided",
		Upstream:    "lib/ci/inputs/base_input.rb:36",
	},
	{
		Code: INPInputType, Name: "INPInputType", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Input value of the wrong type",
		Description: "The default or the given value of a number, boolean or array input, after GitLab's JSON coercion of its `to_s`, is not of that type: the message ends `a number`, `a boolean` or `an array`.",
		GitLab:      "`<name>` input: <default or provided> value is not a number",
		Upstream:    "lib/ci/inputs/number_input.rb:16",
	},
	{
		Code: INPInputOptions, Name: "INPInputOptions", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Input value not among its options",
		Description: "The value is not one of the input's `options` (compared as strings for a string input, with `==` for a number, item by item for an array), or a boolean input declares `options`.",
		GitLab:      "`<name>` input: `<value>` cannot be used because it is not in the list of allowed options",
		Upstream:    "lib/ci/inputs/string_input.rb:36",
	},
	{
		Code: INPInputRegex, Name: "INPInputRegex", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Input value does not match its regex",
		Description: "A string input's value does not match its RE2 `regex` (unanchored), the regex does not compile, or an input of another type declares `regex`.",
		GitLab:      "`<name>` input: <default or provided> value does not match required RegEx pattern",
		Upstream:    "lib/ci/inputs/string_input.rb:49",
	},
	{
		Code: INPUnknownInputs, Name: "INPUnknownInputs", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "Unknown input arguments",
		GitLab:   "unknown input arguments: <names>",
		Upstream: "lib/gitlab/ci/config/interpolation/inputs.rb:41",
	},
	{
		Code: INPAccess, Name: "INPAccess", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid interpolation access",
		Description: "A block's access path is not `<context>.<name>`, names a context or input that does not exist, indexes a value that is not an array or past its end, or is over 1 024 bytes. Interpolation stops at the first invalid block.",
		GitLab:      "unknown interpolation provided: `<key>` in `<access>`",
		Upstream:    "lib/gitlab/ci/config/interpolation/access.rb:67",
	},
	{
		Code: INPFunction, Name: "INPFunction", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid interpolation function",
		Description: "A block names an unknown function, more than three, `split` before the last place, or a function that fails on its value (for example `truncate` on a number).",
		GitLab:      "error in `<function>` function: <message>",
		Upstream:    "lib/gitlab/ci/config/interpolation/functions/base.rb:42",
	},
	{
		Code: INPTooManyBlocks, Name: "INPTooManyBlocks", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "Too many interpolation blocks",
		GitLab:   "too many interpolation blocks",
		Upstream: "lib/gitlab/ci/config/interpolation/template.rb:85",
	},
	{
		Code: INPConfigTooLarge, Name: "INPConfigTooLarge", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Configuration too large to interpolate",
		Description: "Interpolation visits more than 500 000 values of the content document (a Symbol counts twice, an alias each time it is used).",
		GitLab:      "config too large",
		Upstream:    "lib/gitlab/ci/config/interpolation/config.rb:74",
	},
	{
		Code: INPNodeTooLarge, Name: "INPNodeTooLarge", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "String too large to interpolate",
		GitLab:   "config node too large",
		Upstream: "lib/gitlab/ci/config/interpolation/config.rb:77",
	},
	{
		Code: INPHeaderInclude, Name: "INPHeaderInclude", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "Invalid `spec:include`",
		Description: "A location of the header's `spec:include` is not a `local`, `remote` or `project` include, or the file it names fails as an include fails, or holds a key other than `inputs`. The message is the include's own.",
		GitLab:      "Header include file `<location>` contains unknown keys: [:<key>]",
		Upstream:    "lib/gitlab/ci/config/external/file/base.rb:133",
	},
	{
		Code: INPDuplicateInputs, Name: "INPDuplicateInputs", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:    "Input declared more than once",
		GitLab:   "Duplicate input keys found: <names>. Input keys must be unique across all included files and inline specifications.",
		Upstream: "lib/gitlab/ci/config/external/header/processor.rb:35",
	}, {
		Code: INPOptionsCrash, Name: "INPOptionsCrash", Severity: SeverityError, Stage: prov.StageLoaded,
		Title:       "GitLab crashes on the `options` of an input",
		Description: "This is a crash of GitLab, not a validation. The `options` of an input of the header is a number with a decimal point, `true`, `false` or a `!reference`, and the check of how many there are raises a `NoMethodError` that nothing in the configuration code rescues: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the file is reported as not checked (`TOOL001`, `inputs.types`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/config/entry/base_input.rb:31",
		Crash:       "inputs.types",
	},

	// KEY: stage 6, the entries. GitLab collects every error, in its own order.
	{
		Code: KEYUnknownKeys, Name: "KEYUnknownKeys", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Unknown keys",
		Description: "An entry has keys it does not know, listed in configuration order. The entry is invalid, so none of its children is created and none of their errors is reported.",
		GitLab:      "<location> config contains unknown keys: <keys>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:14",
	},
	{
		Code: KEYDisallowedKeys, Name: "KEYDisallowedKeys", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Disallowed keys",
		Description: "An entry has keys that a condition rules out, such as `only` with `rules`.",
		GitLab:      "<location> config <message or contains disallowed keys>: <keys>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:26",
	},
	{
		Code: KEYRequiredKeys, Name: "KEYRequiredKeys", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Missing required keys",
		Description: "An entry lacks keys it requires, listed in declaration order.",
		GitLab:      "<location> config missing required keys: <keys>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:39",
	},
	{
		Code: KEYOneOfKeys, Name: "KEYOneOfKeys", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Not exactly one of a set of keys",
		Description: "An entry must use exactly one of a set of keys and uses none or several.",
		GitLab:      "<location> config must use exactly one of these keys: <keys>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:50",
	},
	{
		Code: KEYExclusiveKeys, Name: "KEYExclusiveKeys", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Keys that exclude each other",
		Description: "An entry uses several keys of a set that cannot be used together, listed in configuration order.",
		GitLab:      "<location> config these keys cannot be used together: <keys>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:61",
	},
	{
		Code: KEYUnknownValue, Name: "KEYUnknownValue", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Value not allowed",
		Description: "A value is not one of the values the entry allows (allowed_values, allowed_array_values or ActiveModel inclusion).",
		GitLab:      "<location> <attribute> unknown value: <value>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:67",
	},
	{
		Code: KEYType, Name: "KEYType", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Wrong type",
		Description: "A value has the wrong type or shape: not a hash, a string, an array of strings, a boolean, a nested array up to a depth, and so on.",
		GitLab:      "<location> <attribute> should be <type>",
		Upstream:    "lib/gitlab/config/entry/validators.rb:423",
	},
	{
		Code: KEYBlank, Name: "KEYBlank", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Blank value",
		Description: "A value that must be present is nil, false, empty or a string of only ASCII white space and null bytes (ActiveModel presence).",
		GitLab:      "<location> <attribute> can't be blank",
		Upstream:    "lib/gitlab/config/entry/validator.rb:7",
	},
	{
		Code: KEYPresent, Name: "KEYPresent", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Value must be absent",
		Description: "A value that must be blank is present (ActiveModel absence).",
		GitLab:      "<location> <attribute> must be blank",
		Upstream:    "lib/gitlab/config/entry/validator.rb:7",
	},
	{
		Code: KEYFormat, Name: "KEYFormat", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Wrong format",
		Description: "A value does not match the format the entry requires: a regular expression, an RE2 pattern, a path without `/`.",
		GitLab:      "<location> <attribute> is invalid",
		Upstream:    "lib/gitlab/config/entry/validator.rb:7",
	},
	{
		Code: KEYLength, Name: "KEYLength", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Wrong length",
		Description: "A value is longer or shorter than the entry allows (ActiveModel length).",
		GitLab:      "<location> <attribute> is too long (maximum is <count> characters)",
		Upstream:    "lib/gitlab/config/entry/validator.rb:7",
	},
	{
		Code: KEYNumber, Name: "KEYNumber", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Not a number in range",
		Description: "A value is not a number, not an integer, or out of range (ActiveModel numericality).",
		GitLab:      "<location> <attribute> is not a number",
		Upstream:    "lib/gitlab/config/entry/validator.rb:7",
	},
	{
		Code: KEYDuration, Name: "KEYDuration", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Invalid duration",
		Description: "A value is not a duration ChronicDuration parses to a non-zero value, or is longer than the limit. A value that is not a duration and has a limit gets both messages.",
		GitLab:      "<location> <attribute> should be a duration",
		Upstream:    "lib/gitlab/config/entry/validators.rb:160",
	},
	{
		Code: KEYInvalid, Name: "KEYInvalid", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Entry check failed",
		Description: "An entry-specific check failed, such as a job that is neither a job nor a bridge, or too many caches.",
		GitLab:      "<location> <message>",
		Upstream:    "lib/gitlab/config/entry/validator.rb:10",
	},
	{
		Code: KEYUnknownShape, Name: "KEYUnknownShape", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Value of no known shape",
		Description: "A value matches none of the shapes an entry accepts (its UnknownStrategy). GitLab builds this message outside the validator, so it keeps its case.",
		GitLab:      "<location> has to be either <shapes>",
		Upstream:    "lib/gitlab/ci/config/entry/policy.rb:61",
	},
	{
		Code: KEYWarning, Name: "KEYWarning", Severity: SeverityWarning, Stage: prov.StageComposed,
		Title:       "Entry warning",
		Description: "An entry warns, for example about `rules:when` without `workflow:rules`. A warning keeps its case.",
		GitLab:      "<location> <message>",
		Upstream:    "lib/gitlab/config/entry/node.rb:68",
	},
	{
		Code: KEYInheritConflict, Name: "KEYInheritConflict", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "Key in both top level and default:",
		Description: "A key such as `image` is set both at the top level and in `default:`. GitLab raises: this is its only error, with no warnings.",
		GitLab:      "<key> is defined in top-level and `default:` entry",
		Upstream:    "lib/gitlab/ci/config/entry/default.rb:79",
	},
	{
		Code: KEYReleaseCrash, Name: "KEYReleaseCrash", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "GitLab crashes on the value of a `release`",
		Description: "This is a crash of GitLab, not a validation. A `release` is not a hash, or its `ref` or `released_at` is not a string (a symbol such as `:main` included, save a `ref` that looks like a commit SHA or starts with `refs/heads/` or `refs/remotes/`), and Ruby raises a `TypeError` or a `NoMethodError` that nothing in the configuration code rescues: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `keyword.release`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/pipeline/chain/config/process.rb:39",
		Crash:       "keyword.release",
	}, {
		Code: KEYInputOptionsCrash, Name: "KEYInputOptionsCrash", Severity: SeverityError, Stage: prov.StageComposed,
		Title:       "GitLab crashes on the `options` of a job input",
		Description: "This is a crash of GitLab, not a validation. The `options` of an input of a job is a number with a decimal point, `true`, `false`, and the check of how many there are raises a `NoMethodError` that nothing in the configuration code rescues: pipeline creation fails with this one error, whatever else the configuration holds. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `keyword.inputs`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/config/entry/base_input.rb:31",
		Crash:       "keyword.inputs",
	},

	// NRM: stage 7, normalisation. GitLab joins its errors into one.
	{
		Code: NRMMatrixVariable, Name: "NRMMatrixVariable", Severity: SeverityError, Stage: prov.StageNormalized,
		Title:       "Undefined matrix variable in needs",
		Description: "A `$[[ matrix.NAME ]]` expression in a job's `needs` names a variable that is not among the job's variables after expansion; the job's needs stay uninterpolated. GitLab reports the distinct messages of every such job as one error, joined by `, `, before its logical checks: the GitLab view holds that joined error on the first diagnostic, the extended view one diagnostic per expression.",
		GitLab:      "<job> job: '<NAME>' does not exist in matrix configuration",
		Upstream:    "lib/gitlab/ci/config/interpolation/matrix_interpolator.rb:53",
	},

	// LOG: stage 8, logical validation. GitLab raises at the first error.
	{
		Code: LOGStageUndefined, Name: "LOGStageUndefined", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Undefined stage",
		Description: "A job's stage, written or the implicit `test`, is not in `stages` (`.pre` and `.post` included). GitLab raises at the first logical error: the GitLab view holds only the first, the extended view every one.",
		GitLab:      "<job> job: chosen stage <stage> does not exist; available stages are <stages>",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:92",
	},
	{
		Code: LOGStageReserved, Name: "LOGStageReserved", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Reserved policy stage",
		Description: "A job's stage is `.pipeline-policy-pre` or `.pipeline-policy-post`, which EE reserves for Pipeline Execution Policies (recorded: testdata/compat/logic/ee-reserved-stage-*.txtar). When a recorded injection gives the stage, it is reported as not checked instead (`TOOL001`, `logic.stages`).",
		GitLab:      "<job> job: chosen stage `<stage>` is reserved for Pipeline Execution Policies",
	},
	{
		Code: LOGNeedUndefined, Name: "LOGNeedUndefined", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Undefined need",
		Description: "A job (or one of its rules) needs a job that is not in the configuration; hidden jobs do not count. An `optional` need is skipped.",
		GitLab:      "<job> job: undefined need: <name>",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:153",
	},
	{
		Code: LOGNeedNameTooLong, Name: "LOGNeedNameTooLong", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Need name too long",
		Description: "A needed job's name is longer than 255 characters (Ci::BuildNeed::MAX_JOB_NAME_LENGTH).",
		GitLab:      "<job> job: need `<name>` name is too long (maximum is 255 characters)",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:158",
	},
	{
		Code: LOGNeedStageOrder, Name: "LOGNeedStageOrder", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Need in a later stage",
		Description: "A needed job's stage comes after the job's, or is not one of the stages.",
		GitLab:      "<job> job: need <name> is not defined in current or prior stages",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:167",
	},
	{
		Code: LOGNeedDuplicated, Name: "LOGNeedDuplicated", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Duplicated need",
		Description: "A needs list names a job more than once; checked after every need of the list passed.",
		GitLab:      "<job> has the following needs duplicated: <names>.",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:143",
	},
	{
		Code: LOGOnStopUndefined, Name: "LOGOnStopUndefined", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Undefined on_stop job",
		Description: "An environment's `on_stop` names a job that is not in the configuration.",
		GitLab:      "<job> job: on_stop job <name> is not defined",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:187",
	},
	{
		Code: LOGOnStopNoEnvironment, Name: "LOGOnStopNoEnvironment", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "on_stop job without environment",
		Description: "The `on_stop` job has no `environment`.",
		GitLab:      "<job> job: on_stop job <name> does not have environment defined",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:189",
	},
	{
		Code: LOGOnStopEnvironmentName, Name: "LOGOnStopEnvironmentName", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "on_stop job of another environment",
		Description: "The `on_stop` job's environment has a different name.",
		GitLab:      "<job> job: on_stop job <name> have different environment name",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:192",
	},
	{
		Code: LOGOnStopAction, Name: "LOGOnStopAction", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "on_stop job without action stop",
		Description: "The `on_stop` job's environment does not have `action: stop`.",
		GitLab:      "<job> job: on_stop job <name> needs to have action stop defined",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:197",
	},
	{
		Code: LOGSelfNeed, Name: "LOGSelfNeed", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Job needs itself",
		Description: "A job reached by Ruby's TSort over the job needs needs itself.",
		GitLab:      "The pipeline has circular dependencies: self-dependency: <job>",
		Upstream:    "lib/gitlab/ci/yaml_processor/dag.rb:27",
	},
	{
		Code: LOGCycle, Name: "LOGCycle", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Circular needs",
		Description: "The job needs form a cycle: the first strongly connected component of several jobs TSort completes, names in Ruby inspect form.",
		GitLab:      "The pipeline has circular dependencies: topological sort failed: [<names>]",
		Upstream:    "lib/gitlab/ci/yaml_processor/dag.rb:21",
	},
	{
		Code: LOGDependencyUndefined, Name: "LOGDependencyUndefined", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Undefined dependency",
		Description: "A job's `dependencies` names a job that is not in the configuration; hidden jobs do not count. Checked after the job's stage and before its needs.",
		GitLab:      "<job> job: undefined dependency: <name>",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:153",
	},
	{
		Code: LOGDependencyStageOrder, Name: "LOGDependencyStageOrder", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Dependency in a later stage",
		Description: "A job named in `dependencies` is in a later stage than the job, or its stage is not one of the stages.",
		GitLab:      "<job> job: dependency <name> is not defined in current or prior stages",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:167",
	},
	{
		Code: LOGPagesPublish, Name: "LOGPagesPublish", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Pages publish path given twice",
		Description: "A job with a `pages:` hash sets `publish` and `pages:publish` both.",
		GitLab:      "<job> job: use either <job>:publish or <job>:pages:publish",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:200-205",
	},
	{
		Code: LOGIdentityUnavailable, Name: "LOGIdentityUnavailable", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "Identity needs Google Cloud support",
		Description: "A job sets `identity: google_cloud` and the instance is self-managed: the feature is not available. Checked after the job's other logical checks (recorded: testdata/compat/keywords/identity-*.txtar).",
		GitLab:      "<job> job: The google_cloud_support feature is not available",
	},
	{
		Code: LOGTriggerJobCrash, Name: "LOGTriggerJobCrash", Severity: SeverityError, Stage: prov.StageLogic,
		Title:       "GitLab crashes on the `job` of a `trigger:include` item",
		Description: "This is a crash of GitLab, not a validation. The `job` of a `trigger:include` item is not a string or a symbol (a number, `true`, a non-empty list or hash; an empty one too when the item has no `artifact`), and the logical check of the dependency raises a `NoMethodError` that nothing in the configuration code rescues: pipeline creation fails with this one error. An error GitLab raises earlier in the logical checks is reported instead. The id is the request's correlation id, different on every real request; the tool writes 26 zeros. In `lint` mode there is no result to compare with (the CI Lint API answers HTTP 500, or the same error when `dry_run` makes it simulate pipeline creation), so the configuration is reported as not checked (`TOOL001`, `keyword.trigger`).",
		GitLab:      "Undefined error (<correlation id>)",
		Upstream:    "lib/gitlab/ci/yaml_processor.rb:147",
		Crash:       "keyword.trigger",
	},

	// RUL: pipeline creation. GitLab joins the errors of every job, in stage
	// order, with a newline into the pipeline's one error: the GitLab view holds
	// it on the first diagnostic, the extended view each job's own message.
	{
		Code: RULParse, Name: "RULParse", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Rule that cannot be evaluated",
		Description: "A clause of a job's rule fails while it is evaluated: `compare_to` names a ref that does not resolve, or a `regexp` is too long once its variables are expanded. GitLab refuses the pipeline when another job of the stage is created. When none is, it creates the job already failed (`rules_parse_failure`), which is not an error.",
		GitLab:      "Failed to parse rule for <job>: <message>",
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:275",
	},
	{
		Code: RULNeedMissing, Name: "RULNeedMissing", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Needed job not in the pipeline",
		Description: "A created job needs a job that its `rules`, `only` or `except` leave out, and the need is not `optional`. GitLab reads the job's own `needs`, not those of the rule that matched. The related site is what left the other job out.",
		GitLab:      "'<job>' job needs '<name>' job, but '<name>' does not exist in the pipeline. This might be because of the only, except, or rules keywords. To need a job that sometimes does not exist in the pipeline, use needs:optional.",
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:185",
	},
	{
		Code: RULNeedUnparsed, Name: "RULNeedUnparsed", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Needed job whose rules cannot be evaluated",
		Description: "A created job needs a job GitLab keeps only as failed, because its rules could not be evaluated and no other job of its stage is created.",
		GitLab:      "'<job>' job needs '<name>' job, but the rules for '<name>' could not be evaluated: <message>",
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:201",
	},
	{
		Code: RULTooManyNeeds, Name: "RULTooManyNeeds", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Too many needs",
		Description: "A created job's own `needs` lists more jobs than the instance's `ci_needs_size_limit`, 50 by default. Whether the needed jobs are created is then not checked.",
		GitLab:      "<job>: one job can only need 50 others, but you have listed <n>. See needs keyword documentation for more details",
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:173",
	},
	{
		Code: RULVariableExpansion, Name: "RULVariableExpansion", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Variables that cannot be expanded",
		Description: "The variables of a created job refer to each other in a circle, or expand to more than 10 MiB. Every source counts, the predefined variables and the project's too, but not the `variables` of the rule that matched.",
		GitLab:      "<job>: circular variable reference detected: [<names>]",
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:215",
	},
	{
		Code: RULNullByte, Name: "RULNullByte", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Null byte in a job",
		Description: "A value or a key of a created job holds a null byte, which GitLab's database cannot store: usually a double-quoted YAML string with `\\0`.",
		GitLab:      `<job>: contains a null byte. For escape codes, use "\e" or "\\033" instead of "\033".`,
		Upstream:    "lib/gitlab/ci/pipeline/seed/build.rb:222",
	},
	{
		Code: RULMissingFact, Name: "RULMissingFact", Severity: SeverityWarning, Stage: prov.StageSimulate,
		Title:       "Fact the context does not give",
		Description: "A rule, or an include, reads something GitLab knows and the `--context` file does not give: a predefined variable, the changed paths, the diff against a ref. The message names the field to add. What reads it is undecided, neither kept nor dropped, and the result is incomplete. It is not `TOOL001`: the tool can decide once the fact is given.",
		Incomplete:  true,
	},
	{
		Code: RULWorkflowParse, Name: "RULWorkflowParse", Severity: SeverityWarning, Stage: prov.StageSimulate,
		Title:       "Workflow rule that cannot be evaluated",
		Description: "A clause of `workflow:rules` fails while it is evaluated. GitLab does not say so: it filters the pipeline with the message it gives when no rule matches.",
		Upstream:    "lib/gitlab/ci/pipeline/chain/evaluate_workflow_rules.rb",
	},
	{
		Code: RULVariablesRefused, Name: "RULVariablesRefused", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "Pipeline variables GitLab refuses",
		Description: "Two pipeline variables of the `--context` file have the same key, or a key is blank, too long or holds another character than letters, digits and `_` (GitLab then says `Failed to build pipeline variables: Validation failed: <reasons>`). GitLab creates no pipeline, whatever the configuration, which it does not read: no other diagnostic is in the GitLab view. Only `simulate` and `explain --why-not` report it; in `pipeline` mode the other commands say with `TOOL001` that the pipeline is not created.",
		GitLab:      "Duplicate variable name: <key>",
		Upstream:    "lib/gitlab/ci/pipeline/chain/build/associations.rb",
	},
	{
		Code: RULEnvironmentNullByte, Name: "RULEnvironmentNullByte", Severity: SeverityError, Stage: prov.StageSimulate,
		Title:       "GitLab crashes on a null byte in an environment name",
		Description: "This is a crash of GitLab, not a validation. The name of a job's environment holds a null byte once its variables are expanded, and GitLab binds it into the query for the scoped variables of the group and of the project, whether they have any or not: Ruby raises an `ArgumentError` (`string contains null byte`) that nothing rescues, and no pipeline is created, not even a failed one, so GitLab gives no message. It replaces the errors of every job. A job the rules leave out counts only when they read variables: any `if` or `only:variables`, or a reference in `changes` or `exists`.",
		Upstream:    "app/models/concerns/has_environment_scope.rb:47",
		Crash:       "simulate",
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
	{
		Code: TOOLInjections, Name: "TOOLInjections", Severity: SeverityInfo,
		Title:       "Server-side injections",
		Description: "A GitLab server can add content the repository does not hold: a required pipeline template, pipeline execution policies. The tool is offline: without `--injections` it says they were not applied; with it, that the recorded file was applied as it says. The merge is the tool's own rule and is not checked against GitLab. It changes no exit code.",
	},
}
