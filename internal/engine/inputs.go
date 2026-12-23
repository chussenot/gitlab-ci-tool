// Upstream: lib/gitlab/ci/project_config/source.rb:59-73

package engine

import (
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// contextDoc is the context file's ID: the root document is 0, and the
// inputs are read before either is registered.
const contextDoc prov.DocID = 1

// pipelineInputs is the `inputs:` of the synthetic wrapper include built
// from the context's pipeline inputs. GitLab YAML.dumps include_inputs with
// String keys and loads the wrapper back, so each JSON value keeps its type
// (an integer literal an Integer, any other number a Float) and every hash
// key becomes a Symbol; compact_blank drops an empty object (nil here).
// Each value is a parse of the context file, the document returned: it must
// be registered second, after the root (contextDoc).
func pipelineInputs(c *evalctx.Context) (*tree.Node, *source.Document, error) {
	if len(c.Inputs) == 0 {
		return nil, nil, nil
	}
	n, err := yamlx.JSON(c.Inputs, c.InputsAt, yamlx.NewLocator(contextDoc, c.File))
	if err != nil {
		return nil, nil, fmt.Errorf("context inputs: %w", err)
	}
	if n.Kind() != tree.KindMap || n.Len() == 0 {
		return nil, nil, nil
	}
	return n, &source.Document{Kind: source.KindInline, Location: "--context", Display: c.Path, Bytes: c.File}, nil
}
