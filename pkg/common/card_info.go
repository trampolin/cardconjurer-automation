package common

type CardInfo interface {
	GetFullName() string
	GetCount() int
	GetNameFront() string
	GetNameBack() string
	GetSet() string
	GetCollectorNumber() string
}
