// Package validate holds input validation rules shared by api and backend.
package validate

import "regexp"

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ID(id string) bool {
	return idRe.MatchString(id)
}
