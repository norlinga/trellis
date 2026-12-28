// Package tickets checks the size of one ticket request.
package tickets

// Allowed reports whether a single request is within the purchase limit.
func Allowed(count int) bool {
	return count >= 1 && count <= 4
}
