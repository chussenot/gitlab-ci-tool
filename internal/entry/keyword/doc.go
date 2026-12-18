// Package keyword holds the entry classes of GitLab's CI keywords
// (lib/gitlab/ci/config/entry/), as entry.Def values: one file per Ruby
// class, named after it, starting with its `// Upstream:` header. The
// framework, and how to write and test a class, is documented in package
// entry.
//
// It is layer L2: it imports internal/entry and the layers below.
package keyword
