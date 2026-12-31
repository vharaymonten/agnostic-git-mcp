package oauthx

// StoreItf keeps refresh tokens between runs. Get returns ErrNoToken when key has none.
type StoreItf interface {
	Get(key string) (string, error)
	Set(key, token string) error
	Delete(key string) error
}
