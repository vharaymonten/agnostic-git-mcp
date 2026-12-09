// Package ptr has pointer helpers for optional fields.
package ptr

// Of returns a pointer to v.
func Of[T any](v T) *T { return &v }

// Deref returns *p, or the zero value when p is nil.
func Deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}
