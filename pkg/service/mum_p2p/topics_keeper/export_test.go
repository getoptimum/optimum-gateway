package topics_keeper

// PersistDone is closed when the persist loop exits, so a test can wait for
// the last write before its temp dir is removed.
func (tk *Service) PersistDone() <-chan struct{} { return tk.done }
