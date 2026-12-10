// Package nativesupport contains raw Go records shared by the Go behavioral
// tests and their concretely typed Kinmokusei entry points.
package nativesupport

type Any = any

type DIService struct {
	Name       string
	Dependency *DIService
}
type AuthUser struct {
	Name  string
	Admin bool
}
type EventRecord struct{ ID int }
