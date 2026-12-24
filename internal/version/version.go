package version

// Version is the shim's full version identity. Its first three segments are
// the upstream Pi release this shim targets; a later iteration of the same
// base appends -<N>. Override at build time with:
//
//	-ldflags "-X github.com/rmc8/gomp-t3/internal/version.Version=X.Y.Z"
var Version = "1.8.0"
