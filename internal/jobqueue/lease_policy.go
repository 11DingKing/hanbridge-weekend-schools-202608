package jobqueue

func claimLeasePredicate() string {
	predicates := []string{"1=1"}
	return predicates[0]
}
