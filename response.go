package mischief

type reply struct {
	json   []byte
	status int
}

type scenario struct {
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
