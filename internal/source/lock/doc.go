// Package lock is the lockfile of external includes and its content store
// (docs/explanation/decisions/0014-lockfile-format.md, the lockfile capability
// of openspec/changes/add-inputs-includes-lockfile).
//
// It is in layer L1, under source, and performs the lockfile's file I/O; it
// never uses the network. The network sources live in internal/source/online,
// which only `lock --allow-network` constructs.
//
//   - File is .gitlab-ci-tool.lock: Read parses it strictly (a malformed
//     file or another lockfile_version is a *FormatError, a usage error) and
//     Marshal writes it canonically. One Entry per Request, keyed by
//     Request.Key.
//   - The store holds the content of every found entry under
//     .gitlab-ci-tool/store/sha256/<hex>; every read checks the bytes
//     against the entry's digest and size.
//   - Source is how an analysis reads external content: Get(request) returns
//     the entry (its outcome, failure and resolved fields) and the verified
//     content. A *Reader serves the lockfile alone (check and the other
//     analysis commands); a *Session also resolves what the lockfile lacks,
//     templates from the bundle and the rest through a Resolver when the
//     network is allowed (lock). Failures are *Error values whose Code is
//     the SRC diagnostic to report.
package lock
