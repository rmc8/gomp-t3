package cli

import "regexp"

// VersionInfo is the derived shim identity.
type VersionInfo struct {
	PiBase    string
	Iteration string
	Full      string
}

var versionRe = regexp.MustCompile(`^(\d+\.\d+\.\d+)(?:-(\d+))?$`)

// ShimVersionInfo derives the shim's version identity from a full version.
func ShimVersionInfo(version string) (VersionInfo, bool) {
	m := versionRe.FindStringSubmatch(version)
	if m == nil {
		return VersionInfo{}, false
	}
	iteration := m[2]
	if iteration == "" {
		iteration = "0"
	}
	return VersionInfo{PiBase: m[1], Iteration: iteration, Full: version}, true
}
