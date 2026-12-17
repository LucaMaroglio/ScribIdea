// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

//go:build !unix

package main

func checkOwner(string) error { return nil }
