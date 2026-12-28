package schema

import "github.com/opencharly/spec/schema"

// Build charly's own native packages: the packaging node of a charly.yml, the charly binary, and the
// formats, variants and licence the call names.
#ReleasePackageSubcommand: schema.#CommandRow & {
	deadline: "30m"
	argument: #ReleasePackageArgument
}

#ReleasePackageArgument: {
	// The charly.yml whose packaging node the build reads.
	candy!: schema.#Text
	// The charly binary to package.
	binary!: schema.#Text
	// The CalVer of the packages.
	version!: schema.#Text
	// The package release, when a version that already shipped is published again.
	release?: schema.#Text
	// Who publishes the packages: Name <address>.
	maintainer!: schema.#Text
	// The page of the packages.
	homepage?: schema.#Text
	// The text of the license the packages are published under.
	license_file!: schema.#Text
	// The architecture of the binary: amd64 or arm64.
	arch!: schema.#Text
	// The variant to build (default: the one keyed by the packaging name).
	variant?: schema.#Text
	// The nFPM formats to build: `deb`, `rpm` or `archlinux` (one --format per format; default: the
	// packaging node's format list, whose tags are `deb`, `rpm` and `pac`).
	format?: [...schema.#Text]
	// The os node or family the plugins a variant names resolve their OS packages against (its
	// `os_override:` keys); required when a variant names plugins.
	os?: schema.#Text
	// The directory the packages are written to.
	out!: schema.#Text
	// The GPG key file for deb and rpm.
	signing_key?: schema.#Text
}
