package calendar

// NativeEventRange validates a restored native event with the same rules used
// by interactive calendar writes, then derives its civil overlap index.
func NativeEventRange(event Event) (string, string, error) {
	if err := validateEvent(event); err != nil {
		return "", "", err
	}
	return eventRange(event)
}
