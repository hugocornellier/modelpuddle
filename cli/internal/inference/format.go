package inference

import "fmt"

func Format(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	if ms < 60_000 {
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	}
	seconds := (ms + 500) / 1000
	return fmt.Sprintf("%d m %02d s", seconds/60, seconds%60)
}
