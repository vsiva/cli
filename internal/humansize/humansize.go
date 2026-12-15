// Package humansize formats byte counts the way `ls -lh` does.
package humansize

import "fmt"

const units = "KMGTPE"

// Format renders n bytes as a short human-readable string using 1024-based
// units: 20B, 1.5K, 580K, 12M, 2.1G.
func Format(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	v := float64(n)
	for i := 0; i < len(units); i++ {
		v /= 1024
		last := i == len(units)-1
		if v < 9.95 {
			return fmt.Sprintf("%.1f%c", v, units[i])
		}
		if v < 1023.5 || last {
			return fmt.Sprintf("%.0f%c", v, units[i])
		}
	}
	panic("unreachable")
}
