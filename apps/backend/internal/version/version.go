package version

// Version is injected from the release tag at build time. Untagged builds must
// not present a stale version to the updater.
var Version = "dev"
