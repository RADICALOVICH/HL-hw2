package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gorilla/mux"

	"hw2/users/models"
	"hw2/users/services"
)

type userHandler struct {
	users *services.Users
}

func RegisterUsers(router *mux.Router, users *services.Users) {
	h := userHandler{users: users}
	router.HandleFunc("/api/users", h.list).Methods(http.MethodGet)
	router.HandleFunc("/api/users", h.create).Methods(http.MethodPost)
	router.HandleFunc("/api/users/{id}", h.get).Methods(http.MethodGet)
	router.HandleFunc("/api/users/{id}", h.update).Methods(http.MethodPut)
	router.HandleFunc("/api/users/{id}", h.delete).Methods(http.MethodDelete)
}

func (h userHandler) list(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.users.List())
}

func (h userHandler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	user, found := h.users.Get(id)
	if !found {
		writeError(w, http.StatusNotFound, services.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h userHandler) create(w http.ResponseWriter, r *http.Request) {
	input, ok := readUser(w, r)
	if !ok {
		return
	}
	user, err := h.users.Create(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	w.Header().Set("Location", "/api/users/"+strconv.Itoa(user.ID))
	writeJSON(w, http.StatusCreated, user)
}

func (h userHandler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	input, ok := readUser(w, r)
	if !ok {
		return
	}
	user, err := h.users.Update(id, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h userHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	if err := h.users.Delete(id); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func readID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "id must be a positive integer")
		return 0, false
	}
	return id, true
}

func readUser(w http.ResponseWriter, r *http.Request) (models.UserInput, bool) {
	var input models.UserInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&input)
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if err == io.EOF {
			err = nil
		} else if err == nil {
			err = errors.New("unexpected second JSON value")
		}
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "body exceeds 4096 bytes")
		} else {
			writeError(w, http.StatusBadRequest, "expected one JSON object with name and email")
		}
		return input, false
	}

	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.TrimSpace(input.Email)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 {
		writeError(w, http.StatusBadRequest, "name must contain 1 to 100 characters")
		return input, false
	}
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email || len(input.Email) > 254 {
		writeError(w, http.StatusBadRequest, "email must be a valid address")
		return input, false
	}
	return input, true
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, services.ErrAuditBusy):
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusServiceUnavailable, err.Error())
	default:
		slog.Error("user operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("write HTTP response", "error", err)
	}
}
