package api

import "net/http"

func (s *server) registerKeys(mux *http.ServeMux)          {}
func (s *server) rateLimit(next http.Handler) http.Handler { return next }
