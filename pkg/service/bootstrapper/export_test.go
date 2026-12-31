package bootstrapper

import "time"

func SetExternalIPsFunc(fn func() (string, string, error)) func() {
	prev := getExternalIPs
	getExternalIPs = fn
	return func() { getExternalIPs = prev }
}

func SetStartedAtMs(s *Service, ms int64) {
	s.startedAtMs = ms
}

func SetExportRetryWait(d time.Duration) func() {
	prev := exportRetryWait
	exportRetryWait = d
	return func() { exportRetryWait = prev }
}

func PendingExportCount(s *Service) int {
	return s.resendList.Len()
}
