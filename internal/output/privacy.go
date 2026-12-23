// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package output

import (
	"encoding/json"
	"io"

	"github.com/sudosoc/argus/internal/models"
	"github.com/sudosoc/argus/internal/privacyaudit"
)

// writePrivacyJSON writes "what left this machine": hosts, collectors and which typed details each address carried (no values).
func writePrivacyJSON(w io.Writer, r *models.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(privacyaudit.Build(r))
}

func writePrivacyMD(w io.Writer, r *models.Report) error {
	_, err := io.WriteString(w, privacyaudit.Build(r).Markdown())
	return err
}
