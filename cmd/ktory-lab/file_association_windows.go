package main

import (
	"errors"
	"syscall"
	"unsafe"
)

type currentUserRegistry struct{}

func platformFileAssociationRegistry() fileAssociationRegistry { return currentUserRegistry{} }

var (
	associationAdvapi32 = syscall.NewLazyDLL("advapi32.dll")
	regCreateKey        = associationAdvapi32.NewProc("RegCreateKeyExW")
	regSetValue         = associationAdvapi32.NewProc("RegSetValueExW")
	associationNotify   = syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify")
)

func openAssociationKey(path string) (syscall.Handle, error) {
	keyPath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var key syscall.Handle
	err = syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, keyPath, 0, syscall.KEY_QUERY_VALUE, &key)
	return key, err
}

func (currentUserRegistry) readString(path, name string) (string, error) {
	key, err := openAssociationKey(path)
	if err != nil {
		return "", err
	}
	defer syscall.RegCloseKey(key)
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", err
	}
	var kind, size uint32
	if err := syscall.RegQueryValueEx(key, valueName, nil, &kind, nil, &size); err != nil {
		return "", err
	}
	if kind != syscall.REG_SZ && kind != syscall.REG_EXPAND_SZ {
		return "", errors.New("file association command is not a string")
	}
	if size == 0 {
		return "", nil
	}
	value := make([]uint16, (size+1)/2)
	if err := syscall.RegQueryValueEx(key, valueName, nil, &kind, (*byte)(unsafe.Pointer(&value[0])), &size); err != nil {
		return "", err
	}
	return syscall.UTF16ToString(value[:(size+1)/2]), nil
}

func (currentUserRegistry) hasValue(path, name string) bool {
	key, err := openAssociationKey(path)
	if err != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	var size uint32
	return syscall.RegQueryValueEx(key, valueName, nil, nil, nil, &size) == nil
}

func (currentUserRegistry) writeString(path, name, value string) error {
	keyPath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	valueName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	var key syscall.Handle
	result, _, _ := regCreateKey.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(keyPath)),
		0, 0, 0, syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&key)), 0)
	if result != 0 {
		return syscall.Errno(result)
	}
	defer syscall.RegCloseKey(key)
	result, _, _ = regSetValue.Call(uintptr(key), uintptr(unsafe.Pointer(valueName)),
		0, syscall.REG_SZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}

func (currentUserRegistry) notifyChanged() {
	const shellAssociationChanged = 0x08000000
	associationNotify.Call(shellAssociationChanged, 0, 0, 0)
}
