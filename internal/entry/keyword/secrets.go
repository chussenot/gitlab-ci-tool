// Behaviour derived from the oracle recordings testdata/compat/keywords/secrets-*.txtar
// and kw-secrets-*.txtar (EE v19.7.0), not from GitLab source. Where a message
// or a key list appears below, a recording shows it.

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// secretProviders are the keys of which a secret uses exactly one, in the
// order of the message of secrets-no-provider (kw-secrets-no-provider-invalid).
var secretProviders = []string{"vault", "azure_key_vault", "gcp_secret_manager", "gitlab_secrets_manager", "aws_secrets_manager"}

const gcpProvider = "gcp_secret_manager"

// Secrets is a job's EE `secrets:`: a hash of secret name to Secret
// (kw-secrets-string-invalid, secrets-array, secrets-empty-hash).
var Secrets = &entry.Def{
	Name: "Secrets",
	Kind: entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Secret },
}

// gcpPresent is whether the secret names a GCP provider with a value that is
// not blank: secrets-gcp-empty-hash and -string show that `{}`, `”`, `[]`,
// false and null do not require a token and `x` does.
func gcpPresent(n *entry.Node) bool {
	c := n.Config()
	return isKind(c, tree.KindMap) && !entry.Blank(get(c, gcpProvider))
}

// Secret is one secret: exactly one provider, with an optional `file` and
// `token`. Its errors come in the order the secrets-order-* fixtures show:
// the secret's own (secrets-gcp-token-blank-*: the type of `token` before its presence), then vault,
// aws, file, azure, gcp. The `gitlab_secrets_manager`
// provider cannot be recorded (the oracle lacks the model its entry needs), so
// it is accepted as a key and reported as not checked.
var Secret = &entry.Def{
	Name: "Secret",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys(append(append([]string(nil), secretProviders...), "file", "token")...)),
		entry.Validates("config", entry.OnlyOneOfKeys(secretProviders...)),
		entry.Validates("token", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("token", entry.Presence().WithMessage("is required with gcp secrets manager")).If(gcpPresent),
	},
	Children: []entry.Child{
		{Key: "vault", Def: VaultSecret},
		{Key: "aws_secrets_manager", Def: AWSSecret},
		{Key: "file", Def: secretFile},
		{Key: "azure_key_vault", Def: AzureSecret},
		{Key: gcpProvider, Def: GCPSecret},
		{Key: "gitlab_secrets_manager", Def: entry.Unsupported("keyword.secrets")},
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), true,
			kv{"vault", childValue(n, "vault")},
			kv{"azure_key_vault", childValue(n, "azure_key_vault")},
			kv{gcpProvider, childValue(n, gcpProvider)},
			kv{"aws_secrets_manager", childValue(n, "aws_secrets_manager")},
			kv{"file", childValue(n, "file")},
			kv{"token", n.Attr("token")})
	},
}

// secretFile is the boolean `file:` of a secret (secrets-file-*).
var secretFile = &entry.Def{
	Name:        "Boolean",
	Validations: []entry.Validation{entry.Validates("config", entry.Boolean())},
}

func shouldBeHashOrString(n *entry.Node) []string {
	return []string{n.Location() + " should be a hash or a string"}
}

// VaultSecret is a secret's `vault:`: a "path/field@engine" string or a hash
// (secrets-vault-*).
var VaultSecret = &entry.Def{
	Name: "Vault",
	Strategies: []entry.Strategy{
		{Def: vaultString, If: isStr},
		{Def: vaultHash, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{Name: "UnknownStrategy", Errors: shouldBeHashOrString},
}

// vaultString is the string form. The recordings secrets-vault-string-* show
// its reading: the engine path is what follows the last "@" when one is not
// the first character (else "kv-v2"), the field what follows the last "/" of
// the rest (the path is what precedes it, "" when there is none).
var vaultString = &entry.Def{
	Name:        "String",
	Validations: []entry.Validation{entry.Validates("config", entry.Presence())},
	Value: func(n *entry.Node) *tree.Node {
		s, _ := n.Config().Text()
		m := n.Normalized(n.Config())
		rest, engine := s, ""
		if i := strings.LastIndex(s, "@"); i > 0 {
			rest, engine = s[:i], s[i+1:]
		} else {
			engine = "kv-v2"
		}
		path, field := "", rest
		if i := strings.LastIndex(rest, "/"); i >= 0 {
			path, field = rest[:i], rest[i+1:]
		}
		str := func(x string) *tree.Node { return tree.TextOf(n.Config(), false).WithText(x).Str(m) }
		return symMap(m, false,
			kv{"engine", symMap(m, false, kv{"name", entry.Inject("kv-v2", "default Vault engine name", "testdata/compat/keywords/secrets-vault-valid.txtar")}, kv{"path", str(engine)})},
			kv{"path", str(path)}, kv{"field", str(field)})
	},
}

// vaultHash is the hash form: engine, path and field (secrets-vault-hash-*).
var vaultHash = &entry.Def{
	Name: "Hash",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("engine", "path", "field")),
		entry.Validates("path", entry.Presence(), entry.Type(entry.ClassString)),
		entry.Validates("field", entry.Presence(), entry.Type(entry.ClassString)),
		entry.Validates("engine", entry.Presence(), entry.Type(entry.ClassHash)),
	},
	Children: []entry.Child{{Key: "engine", Def: vaultEngine}},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false,
			kv{"engine", n.ChildValue("engine")}, kv{"path", n.Attr("path")}, kv{"field", n.Attr("field")})
	},
}

// vaultEngine is the engine of a Vault hash: a name and a path.
var vaultEngine = &entry.Def{
	Name: "Engine",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("name", "path")),
		entry.Validates("config", entry.RequiredKeys("name", "path")),
		entry.Validates("name", entry.Presence(), entry.Type(entry.ClassString)),
		entry.Validates("path", entry.Presence(), entry.Type(entry.ClassString)),
	},
	Value: func(n *entry.Node) *tree.Node { return n.Config() },
}

// AzureSecret is a secret's `azure_key_vault:`: a name and an optional
// version, both strings (secrets-azure-*); the absent version is null.
var AzureSecret = &entry.Def{
	Name: "AzureKeyVault",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("name", "version")),
		entry.Validates("name", entry.Presence(), entry.Type(entry.ClassString)),
		entry.Validates("version", entry.Type(entry.ClassString)).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"name", n.Attr("name")}, kv{"version", n.Attr("version")})
	},
}

// GCPSecret is a secret's `gcp_secret_manager:`: a name and an optional
// alphanumeric version, "latest" when absent and a String when written as an
// Integer (secrets-gcp-*).
var GCPSecret = &entry.Def{
	Name: "GcpSecretManager",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("name", "version")),
		entry.Validates("name", entry.Presence(), entry.Type(entry.ClassString)),
		entry.Validates("version", entry.Alphanumeric()).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		v := n.Attr("version")
		switch {
		case isNil(v):
			v = entry.Inject("latest", "default GCP secret version", "testdata/compat/keywords/secrets-gcp-no-version.txtar")
		case !isStr(v):
			v = tree.NewStr(toS(v), n.Normalized(v))
		}
		return symMap(m, false, kv{"name", n.Attr("name")}, kv{"version", v})
	},
}

// awsKeys are the keys of an AWS secret hash in the order of its value
// (secrets-aws-minimal).
var awsKeys = []string{"secret_id", "version_id", "version_stage", "region", "role_arn", "field", "role_session_name"}

// AWSSecret is a secret's `aws_secrets_manager:`: a secret id string or a
// hash (secrets-aws-*).
var AWSSecret = &entry.Def{
	Name: "AwsSecretsManager",
	Strategies: []entry.Strategy{
		{Def: awsString, If: isStr},
		{Def: awsHash, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{Name: "UnknownStrategy", Errors: shouldBeHashOrString},
}

// awsString is the string form: a secret id, or "id#field"
// (secrets-aws-string-*). "id#" has no field, "#" a null id and field.
var awsString = &entry.Def{
	Name: "String",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validate(func(v *entry.V) {
			if strings.Count(toS(v.Config()), "#") > 1 {
				v.Add("config", "must contain at most one '#'")
			}
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		s := tree.TextOf(n.Config(), false)
		id, field, found := strings.Cut(s.String(), "#")
		str := func(x string) *tree.Node { return s.WithText(x).Str(m) }
		switch {
		case !found:
			return symMap(m, false, kv{"secret_id", n.Config()})
		case field != "":
			return symMap(m, false, kv{"secret_id", str(id)}, kv{"field", str(field)})
		case id != "":
			return symMap(m, false, kv{"secret_id", str(id)})
		}
		return symMap(m, false, kv{"secret_id", nil}, kv{"field", nil})
	},
}

var awsHash = &entry.Def{
	Name: "Hash",
	Kind: entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys(awsKeys...)),
		entry.Validates("secret_id", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("region", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("version_id", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("version_stage", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("role_arn", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("role_session_name", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("field", entry.Type(entry.ClassString)).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		pairs := make([]kv, len(awsKeys))
		for i, k := range awsKeys {
			pairs[i] = kv{k, n.Attr(k)}
		}
		return symMap(n.Normalized(n.Config()), false, pairs...)
	},
}
