// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package migrations incorpora nel binario gli script di ciascun database.
package migrations

import "embed"

//go:embed sqlite/*.sql postgres/*.sql mariadb/*.sql
var FS embed.FS
