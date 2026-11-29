package models

import (
	"time"
)

type UserRole string

const (
	RoleSuperAdmin UserRole = "SUPER_ADMIN"
	RoleHOD        UserRole = "HOD"
	RoleLecturer   UserRole = "LECTURER"
	RoleStudent    UserRole = "STUDENT"
)

type User struct {
	ID           string    `db:"id" json:"id"`
	Role         UserRole  `db:"role" json:"role"`
	FirstName    string    `db:"first_name" json:"first_name"`
	LastName     string    `db:"last_name" json:"last_name"`
	OtherNames   *string   `db:"other_names" json:"other_names,omitempty"`
	Email        string    `db:"email" json:"email"`
	PasswordHash string    `db:"password_hash" json:"-"`
	MatricNo     *string   `db:"matric_no" json:"matric_no,omitempty"`
	IsActive     bool      `db:"is_active" json:"is_active"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
}

type Profile struct {
	UserID      string    `db:"user_id" json:"user_id"`
	Phone       *string   `db:"phone" json:"phone,omitempty"`
	FacultyID   *string   `db:"faculty_id" json:"faculty_id,omitempty"`
	DepartmentID *string  `db:"department_id" json:"department_id,omitempty"`
	Level       *int      `db:"level" json:"level,omitempty"`
	PictureURL  *string   `db:"picture_url" json:"picture_url,omitempty"`
	CompletedAt *time.Time `db:"completed_at" json:"completed_at,omitempty"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
}

type UserResponse struct {
	ID         string     `json:"id"`
	Role       UserRole   `json:"role"`
	FirstName  string     `json:"first_name"`
	LastName   string     `json:"last_name"`
	OtherNames *string    `json:"other_names,omitempty"`
	Email      string     `json:"email"`
	MatricNo   *string    `json:"matric_no,omitempty"`
	IsActive   bool       `json:"is_active"`
	Profile    *Profile   `json:"profile,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}
