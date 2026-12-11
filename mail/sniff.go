package mail

import "net/http"

// httpDetect sniffs a content type from data.
func httpDetect(data []byte) string { return http.DetectContentType(data) }
