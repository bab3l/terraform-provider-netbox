package testutil

// InitPrivate gives a response a private state, for unit tests that call a
// method of a resource directly: InitPrivate(&resp.Private). The type of the
// private state is internal to the framework.
func InitPrivate[T any](private **T) { *private = new(T) }
