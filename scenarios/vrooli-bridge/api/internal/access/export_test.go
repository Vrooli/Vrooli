package access

import "context"

// Look is one round of Run.
func (s *Service) Look(ctx context.Context) error { return s.look(ctx) }
