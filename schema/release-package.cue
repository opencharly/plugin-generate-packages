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
	// The formats to build (one --formats per format; default: the packaging node's format list).
	formats?: [...schema.#Text]
	// The directory the packages are written to.
	out!: schema.#Text
	// The GPG key file for deb and rpm (passphrase: NFPM_PASSPHRASE).
	signing_key?: schema.#Text
	// The PFX certificate file for msix (passphrase: NFPM_MSIX_PASSPHRASE).
	msix_pfx?: schema.#Text
	// The logo file msix requires.
	msix_logo?: schema.#Text
	// The system configuration the package installs at /etc/charly/charly.yml.
	system_config?: schema.#Text
}
