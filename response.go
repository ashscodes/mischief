package mischief

import "time"

type reply struct {
	json   []byte
	status int
}

type scenario struct {
	delay      time.Duration
	failCount  int
	failStatus int
	final      reply
}

func (s scenario) response(attempt int64) reply {
	if attempt <= int64(s.failCount) {
		return reply{
			status: s.failStatus,
		}
	}
	return s.final
}
