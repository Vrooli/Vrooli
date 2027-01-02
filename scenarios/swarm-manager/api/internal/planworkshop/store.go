package planworkshop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"swarm-manager/internal/storage"
)

type Store struct {
	root string
	mu   sync.Mutex
}

func NewStore(dataRoot string) *Store { return &Store{root: filepath.Join(dataRoot, "plan-workshops")} }

func (s *Store) path(id string) (string, error) {
	if strings.TrimSpace(id) == "" || filepath.Base(id) != id {
		return "", fmt.Errorf("invalid workshop id")
	}
	return filepath.Join(s.root, id+".json"), nil
}

func (s *Store) Load(id string) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(id)
}

func (s *Store) loadLocked(id string) (Session, error) {
	path, err := s.path(id)
	if err != nil {
		return Session{}, err
	}
	var session Session
	found, err := storage.ReadJSON(path, &session)
	if err != nil {
		return Session{}, err
	}
	if !found {
		return Session{}, os.ErrNotExist
	}
	if err := session.Validate(); err != nil {
		return Session{}, err
	}
	return session, nil
}

func (s *Store) Save(session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(session)
}

func (s *Store) saveLocked(session Session) error {
	if err := session.Validate(); err != nil {
		return err
	}
	path, err := s.path(session.ID)
	if err != nil {
		return err
	}
	return storage.WriteJSONAtomic(path, session)
}

// claimReviewStart moves a review into its durable pending state only once.
// The read/check/write sequence is atomic with respect to this store so two
// retries cannot both start external review workflows from the same frontier.
func (s *Store) claimReviewStart(id, subjectVersion, planContentHash, now string) (Session, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, err := s.loadLocked(id)
	if err != nil {
		return Session{}, false, err
	}
	if session.Review != nil && (session.Review.State == ReviewPending || session.Review.State == ReviewRunning) {
		return session, false, nil
	}
	if session.SubjectVersion != subjectVersion || session.PlanContentHash != planContentHash {
		return session, false, nil
	}

	pending := ReviewRun{}
	if session.Review != nil {
		pending = *session.Review
	}
	if err := pending.Transition(ReviewPending); err != nil {
		return Session{}, false, err
	}
	pending.Workflow = WorkflowProvenance{}
	pending.AgentSessionID = ""
	pending.Error = ""
	pending.AppliedAt = ""
	session.Review = &pending
	session.UpdatedAt = now
	if err := s.saveLocked(session); err != nil {
		return Session{}, false, err
	}
	return session, true, nil
}
