package mobile

type PetStatus struct {
	Supported bool   `json:"supported"`
	Granted   bool   `json:"granted"`
	Enabled   bool   `json:"enabled"`
	Showing   bool   `json:"showing"`
	Issue     string `json:"issue"`
}
