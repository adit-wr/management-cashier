package handler

import "time"

func jakartaLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*60*60)
	}
	return loc
}

func jakartaNow() time.Time { return time.Now().In(jakartaLocation()) }
