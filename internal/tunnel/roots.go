package tunnel

// A relay image is built FROM scratch and has no system certificate store,
// yet the hub must verify GitHub when someone signs in. These roots are used
// only where the system offers none of its own.
import _ "golang.org/x/crypto/x509roots/fallback"
