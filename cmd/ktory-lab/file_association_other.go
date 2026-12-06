//go:build !windows

package main

func platformFileAssociationRegistry() fileAssociationRegistry { return nil }
