package services

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"

	"hw2/users/models"
)

var (
	ErrNotFound  = errors.New("user not found")
	ErrAuditBusy = errors.New("audit queue is full")
)

type Users struct {
	mu           sync.RWMutex
	users        map[int]models.User
	nextID       int
	enqueueAudit func(AuditEvent) bool
}

func NewUsers(enqueueAudit func(AuditEvent) bool) *Users {
	return &Users{users: make(map[int]models.User), nextID: 1, enqueueAudit: enqueueAudit}
}

func (s *Users) List() []models.User {
	s.mu.RLock()
	users := make([]models.User, 0, len(s.users))
	for _, user := range s.users {
		users = append(users, user)
	}
	s.mu.RUnlock()
	slices.SortFunc(users, func(a, b models.User) int { return cmp.Compare(a.ID, b.ID) })
	return users
}

func (s *Users) Get(id int) (models.User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	user, found := s.users[id]
	return user, found
}

func (s *Users) Create(input models.UserInput) (models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := s.nextID
	if err := s.record("CREATE", id); err != nil {
		return models.User{}, err
	}
	user := models.User{ID: id, Name: input.Name, Email: input.Email}
	s.users[id] = user
	s.nextID++
	return user, nil
}

func (s *Users) Update(id int, input models.UserInput) (models.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, found := s.users[id]; !found {
		return models.User{}, ErrNotFound
	}
	if err := s.record("UPDATE", id); err != nil {
		return models.User{}, err
	}
	user := models.User{ID: id, Name: input.Name, Email: input.Email}
	s.users[id] = user
	return user, nil
}

func (s *Users) Delete(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, found := s.users[id]; !found {
		return ErrNotFound
	}
	if err := s.record("DELETE", id); err != nil {
		return err
	}
	delete(s.users, id)
	return nil
}

// Called with the write lock held, before changing the map. A full queue
// rejects the write and successful events are published in mutation order.
func (s *Users) record(action string, id int) error {
	if !s.enqueueAudit(AuditEvent{Action: action, UserID: id, Timestamp: time.Now().UTC()}) {
		return ErrAuditBusy
	}
	return nil
}
