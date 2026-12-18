// Upstream: lib/gitlab/ci/project_config/source.rb:59-73

package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// pipelineInputs is the `inputs:` of the synthetic wrapper include built
// from the context's pipeline inputs. GitLab YAML.dumps include_inputs with
// String keys and loads the wrapper back, so each JSON value keeps its type
// (an integer literal an Integer, any other number a Float) and every hash
// key becomes a Symbol; compact_blank drops an empty object (nil here).
func pipelineInputs(raw json.RawMessage) (*tree.Node, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	m := tree.Meta{Deriv: prov.Inject(prov.StageLoaded, prov.InjectDetail{
		Reason:   "pipeline input from the --context file",
		Upstream: "lib/gitlab/ci/project_config/source.rb:69",
	})}
	n, err := jsonNode(dec, m)
	if err != nil {
		return nil, fmt.Errorf("context inputs: %w", err)
	}
	if n.Kind() != tree.KindMap || n.Len() == 0 {
		return nil, nil
	}
	return n, nil
}

// jsonNode reads the next JSON value of dec as a tree node with meta m.
func jsonNode(dec *json.Decoder, m tree.Meta) (*tree.Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case nil:
		return tree.NewNull(m), nil
	case bool:
		return tree.NewBool(t, m), nil
	case string:
		return tree.NewStr(t, m), nil
	case json.Number:
		s := t.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return tree.NewInt(i, m), nil
			}
			b, _ := new(big.Int).SetString(s, 10)
			return tree.NewBigInt(b, m), nil
		}
		f, err := strconv.ParseFloat(s, 64) // out of range: ±Inf, as Ruby's Float
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return nil, err
		}
		return tree.NewFloat(f, m), nil
	case json.Delim:
		if t == '[' {
			var items []*tree.Node
			for dec.More() {
				it, err := jsonNode(dec, m)
				if err != nil {
					return nil, err
				}
				items = append(items, it)
			}
			_, err := dec.Token()
			return tree.NewSeq(items, m), err
		}
		b := tree.NewMapBuilder(0)
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := jsonNode(dec, m)
			if err != nil {
				return nil, err
			}
			b.Set(tree.NewSym(k.(string), m), v) // a later duplicate key wins, as in Ruby
		}
		_, err := dec.Token()
		return tree.NewMap(b.Freeze(), m), err
	}
	return nil, fmt.Errorf("unexpected %v", tok)
}
