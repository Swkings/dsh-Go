package social

import "strconv"

// The Workshop owns the credential. Its lock spans verification and the
// local commit only; delivering public cards never needs the credential.
func (s *session) claimIsland(in input, publish bool) error {
	if !in.Consent {
		return errIslandConsent
	}
	if in.FishID != s.self.FishID {
		return errStale
	}
	if s.author == nil || in.AccountID == "" || in.Login == "" {
		return errIslandAuth
	}
	if publish {
		if s.Claimed == nil || s.Claimed.AccountID != in.AccountID || s.Claimed.Login != in.Login {
			return errStale
		}
		if !s.Claimed.Verified {
			return errIslandUnsigned
		}
		in.Card.GitHubLogin = in.Login
		if err := in.Card.Validate(); err != nil {
			return err
		}
	}
	called := false
	err := s.author(func(id int64, login, token string) error {
		called = true
		if id <= 0 || token == "" {
			return errIslandAuth
		}
		if strconv.FormatInt(id, 10) != in.AccountID || login != in.Login {
			return errStale
		}
		if err := RequirePublicText(login); err != nil {
			return err
		}
		client := s.porch.islands
		// On first claim check the user's own GitHub Star before sending
		// the token to the registry. The registry rechecks on every request.
		if !publish {
			if _, err := client.request(s.ctx, islandStarURL, token, nil); err != nil {
				return err
			}
		}
		claim, proof, err := client.claim(s.ctx, id, login, token, s.self.FishID)
		if err != nil {
			return err
		}
		if err := s.ctx.Err(); err != nil {
			return err
		}
		if !publish {
			s.Claimed = claim
			return s.save()
		}
		if !claim.Verified {
			return errIslandUnsigned
		}
		if claim.SerialNo != s.Claimed.SerialNo {
			return errStale
		}
		for _, trait := range islandTraits {
			if claim.DNA[trait.field] != s.Claimed.DNA[trait.field] {
				return errStale
			}
		}
		s.Claimed = claim
		return s.saveCard(in.Card, proof)
	})
	if !called && err != nil && err.Error() != "workshop_busy" {
		return errStorage
	}
	return err
}
