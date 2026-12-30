package common

type CardInfo interface {
	GetFullName() string
	GetCount() int
	GetNameFront() string
	GetNameBack() string // second face; for 3+ faces all faces after the first joined with " // "
	GetSet() string
	GetCollectorNumber() string
}
