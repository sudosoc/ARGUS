// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

// Package bundle seals a case file with a passphrase so it can be shared safely, using age (https://age-encryption.org),
// so the result opens with the standard `age -d` tool too.
package bundle

import (
	"errors"
	"io"

	"filippo.io/age"
)

// MinPassphrase is the shortest passphrase accepted.
const MinPassphrase = 12

// Seal encrypts src to dst with a passphrase.
func Seal(dst io.Writer, src io.Reader, pass string) error {
	if len(pass) < MinPassphrase {
		return errors.New("the passphrase must be at least 12 characters")
	}
	rcp, err := age.NewScryptRecipient(pass)
	if err != nil {
		return err
	}
	w, err := age.Encrypt(dst, rcp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, src); err != nil {
		return err
	}
	return w.Close()
}

// maxOpen bounds what Open will unpack (a case with pictures can be large, but not unbounded).
const maxOpen = 512 << 20

// Open decrypts a sealed bundle.
func Open(dst io.Writer, src io.Reader, pass string) error {
	id, err := age.NewScryptIdentity(pass)
	if err != nil {
		return err
	}
	id.SetMaxWorkFactor(22)
	r, err := age.Decrypt(src, id)
	if err != nil {
		return errors.New("could not open the bundle: wrong passphrase or not an ARGUS bundle")
	}
	n, err := io.Copy(dst, io.LimitReader(r, maxOpen+1))
	if err != nil {
		return err
	}
	if n > maxOpen {
		return errors.New("the bundle is larger than the 512 MB limit")
	}
	return nil
}
