// Copyright (c) 2026 Robert August Vincent II <pillarsdotnet@gmail.com>
// Co-author: Claude Code.
//
// Prove that this build accepts an ssh-mldsa44-ed25519 public key, which is
// the only reason the build exists. debian/rules copies this into the
// Forgejo source tree and runs it, and refuses to package anything if it
// fails.
//
// The failure this guards against is silent. A Forgejo that has lost the
// patch starts, serves the web interface and the registry, and answers git
// over HTTPS; the only symptom is that adding or using the post-quantum key
// fails, which nothing notices until somebody tries. Three separate things
// have to hold, so all three are asserted rather than inferred:
//
//   - x/crypto knows the composite algorithm at all, which is the
//     substituted CL rather than the vendored release;
//   - Forgejo's own type switch returns a key type for it rather than
//     "unsupported key length detection for type";
//   - the default MinimumKeySizes admits that key type, since the switch
//     passing is not enough on its own.
//
// A key is generated here rather than carried in the repository: what is
// being tested is that the algorithm is accepted, not that one particular
// key is, and a generated key keeps anybody's real public key out of a
// mirrored tree.
package main

import (
	"fmt"
	"os"
	"strings"

	"forgejo.org/models/asymkey"
	"forgejo.org/modules/setting"

	"golang.org/x/crypto/ssh"
)

const (
	algo     = "ssh-mldsa44-ed25519"
	wantType = "mldsa44-ed25519"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "mldsa-check: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("mldsa-check: %s accepted as %q\n", algo, wantType)
}

func run() error {
	// Fails to compile, not at runtime, if the substitution did not happen:
	// a released x/crypto has no KeyAlgoMLDSA44Ed25519.
	if ssh.KeyAlgoMLDSA44Ed25519 != algo {
		return fmt.Errorf("x/crypto calls the algorithm %q, not %q",
			ssh.KeyAlgoMLDSA44Ed25519, algo)
	}

	priv, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		return fmt.Errorf("generating a %s key: %w", algo, err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return fmt.Errorf("making a signer: %w", err)
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if got := signer.PublicKey().Type(); got != algo {
		return fmt.Errorf("the generated key reports type %q, not %q", got, algo)
	}

	keyType, length, err := asymkey.SSHNativeParsePublicKey(line + " mldsa-check")
	if err != nil {
		return fmt.Errorf("Forgejo rejected the key: %w", err)
	}
	if keyType != wantType {
		return fmt.Errorf("Forgejo read the key as type %q, not %q", keyType, wantType)
	}

	minimum, ok := setting.SSH.MinimumKeySizes[keyType]
	if !ok {
		return fmt.Errorf("the default MinimumKeySizes has no entry for %q, "+
			"so the key parses and is then refused as too short", keyType)
	}
	if length < minimum {
		return fmt.Errorf("the key measures %d, under the %d minimum for %q",
			length, minimum, keyType)
	}
	return nil
}
