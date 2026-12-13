// Package buildinfo carries values set at build time with
// -ldflags "-X github.com/MikioNatsu/tensei_v2/internal/platform/buildinfo.Version=...".
package buildinfo

var (
	Version = "dev"
	Commit  = ""
)
