package providerhub

import "phoenix/internal/provider"

// LiveSettings resolves a provider's settings and key for a live session, which keeps its own
// connection to the model. The result holds a secret: it must not be logged or sent to the UI.
func (h *Hub) LiveSettings(id provider.ID) (provider.Settings, error) {
	if _, err := h.get(id); err != nil {
		return provider.Settings{}, err
	}
	r, err := h.resolve(id)
	return r.Settings, err
}
