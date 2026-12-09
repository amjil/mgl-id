package account

import "time"

func resetExpiry() time.Time {
	return time.Now().Add(1 * time.Hour)
}

func emailVerifyExpiry() time.Time {
	return time.Now().UTC().Add(24 * time.Hour)
}
