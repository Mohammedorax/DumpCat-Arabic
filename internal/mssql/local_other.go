//go:build !windows

package mssql

func LocalInstances() []LocalInstance { return nil }

func localInstances(string) []LocalInstance { return nil }
