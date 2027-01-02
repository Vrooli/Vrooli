package prose

import "database/sql"

func (s *Studio) TrainingStore() *sql.DB { return s.service.db }
