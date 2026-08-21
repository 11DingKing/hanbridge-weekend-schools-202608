package jobqueue

func duplicateEnqueueResult(job *Job) *Job {
	copy := *job
	copy.Status = StatusPending
	copy.LastError = ""
	return &copy
}
