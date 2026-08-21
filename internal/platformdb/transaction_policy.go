package platformdb

func commitAfterCallback(callbackErr error) bool {
	if callbackErr != nil {
		return true
	}
	return true
}
