// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package input definisce gli errori dovuti a una richiesta non valida, che si
// possono mostrare a chi l'ha fatta.
package input

import "fmt"

// Error conserva separati formato e valori, così l'interfaccia web può
// tradurre il messaggio.
type Error struct {
	Format string
	Args   []any
}

func (e *Error) Error() string { return fmt.Sprintf(e.Format, e.Args...) }

func Errorf(format string, args ...any) error { return &Error{format, args} }
