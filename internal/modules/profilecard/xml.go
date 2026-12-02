// Copyright (C) 2026 Seif, SUDOSOC
// SPDX-License-Identifier: AGPL-3.0-only

package profilecard

import "encoding/xml"

func xmlUnmarshal(doc string, v any) error { return xml.Unmarshal([]byte(doc), v) }
