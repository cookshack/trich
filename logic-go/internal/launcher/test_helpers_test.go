package launcher

import logic "trich"

type profileStoreAlias = logic.ProfileStore
type storeWindowType = logic.StoreWindow
type storeWindowBoundsType = logic.StoreWindowBounds

func logicEnsureGlobalImpl(path string) (*profileStoreAlias, error) {
	return logic.EnsureGlobalStore(path)
}
func logicEnsureProfileImpl(dir, name string) (*profileStoreAlias, error) {
	return logic.EnsureProfileStore(dir, name)
}
func logicReadGlobalImpl(path string) (*profileStoreAlias, error) {
	doc, err := logic.ReadGlobalStore(path)
	if err != nil || doc == nil {
		return nil, err
	}
	// Return a handle for test convenience.
	return logic.EnsureGlobalStore(path)
}
