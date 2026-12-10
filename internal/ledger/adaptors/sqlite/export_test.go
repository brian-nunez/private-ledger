package sqlite

// SetIDGenerator replaces the ID generator for an isolated test repository.
func SetIDGenerator(repo *Repository, newID func() (string, error)) {
	repo.newID = newID
}
