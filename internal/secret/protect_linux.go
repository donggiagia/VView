package secret

import "errors"

// Linux has nothing that every desktop offers and that works without asking
// for a password at each start. What protects the secrets here is that only
// their owner may read the folder and the file, like the keys of SSH.
func protect(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nothing to protect")
	}
	return append([]byte(nil), b...), nil
}

func unprotect(b []byte) ([]byte, error) { return protect(b) }
