//go:build darwin

package secret

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <string.h>
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>

static CFStringRef alvissString(const char *text, size_t length) {
    return CFStringCreateWithBytes(NULL, (const UInt8 *)text, (CFIndex)length, kCFStringEncodingUTF8, false);
}

// alvissQuery returns the query of the generic password of account in the
// service "alviss". The caller releases it.
static CFMutableDictionaryRef alvissQuery(CFStringRef account) {
    CFMutableDictionaryRef query = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    CFDictionarySetValue(query, kSecClass, kSecClassGenericPassword);
    CFDictionarySetValue(query, kSecAttrService, CFSTR("alviss"));
    CFDictionarySetValue(query, kSecAttrAccount, account);
    return query;
}

// alvissKeychainGet stores the value of account in a buffer allocated with
// malloc, which the caller releases with free.
static OSStatus alvissKeychainGet(const char *account, size_t accountLength, char **value, size_t *valueLength) {
    CFStringRef name = alvissString(account, accountLength);
    CFMutableDictionaryRef query = alvissQuery(name);
    CFDictionarySetValue(query, kSecReturnData, kCFBooleanTrue);
    CFDictionarySetValue(query, kSecMatchLimit, kSecMatchLimitOne);
    CFTypeRef result = NULL;
    OSStatus status = SecItemCopyMatching(query, &result);
    *value = NULL;
    *valueLength = 0;
    if (status == errSecSuccess && result != NULL) {
        CFDataRef data = (CFDataRef)result;
        *valueLength = (size_t)CFDataGetLength(data);
        *value = malloc(*valueLength > 0 ? *valueLength : 1);
        if (*value != NULL) {
            memcpy(*value, CFDataGetBytePtr(data), *valueLength);
        }
    }
    if (result != NULL) {
        CFRelease(result);
    }
    CFRelease(query);
    CFRelease(name);
    return status;
}

static OSStatus alvissKeychainSet(const char *account, size_t accountLength, const char *label, size_t labelLength,
                                  const char *value, size_t valueLength) {
    CFStringRef name = alvissString(account, accountLength);
    CFStringRef title = alvissString(label, labelLength);
    CFDataRef data = CFDataCreate(NULL, (const UInt8 *)value, (CFIndex)valueLength);
    CFMutableDictionaryRef query = alvissQuery(name);
    CFMutableDictionaryRef update = CFDictionaryCreateMutable(NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    CFDictionarySetValue(update, kSecValueData, data);
    CFDictionarySetValue(update, kSecAttrLabel, title);
    OSStatus status = SecItemUpdate(query, update);
    if (status == errSecItemNotFound) {
        CFDictionarySetValue(query, kSecValueData, data);
        CFDictionarySetValue(query, kSecAttrLabel, title);
        status = SecItemAdd(query, NULL);
    }
    CFRelease(update);
    CFRelease(query);
    CFRelease(data);
    CFRelease(title);
    CFRelease(name);
    return status;
}

static OSStatus alvissKeychainDelete(const char *account, size_t accountLength) {
    CFStringRef name = alvissString(account, accountLength);
    CFMutableDictionaryRef query = alvissQuery(name);
    OSStatus status = SecItemDelete(query);
    CFRelease(query);
    CFRelease(name);
    return status;
}

// alvissKeychainMessage returns the description of status in a buffer
// allocated with malloc, which the caller releases with free, or NULL.
static char *alvissKeychainMessage(OSStatus status) {
    CFStringRef message = SecCopyErrorMessageString(status, NULL);
    if (message == NULL) {
        return NULL;
    }
    CFIndex size = CFStringGetMaximumSizeForEncoding(CFStringGetLength(message), kCFStringEncodingUTF8) + 1;
    char *text = malloc((size_t)size);
    if (text != NULL && !CFStringGetCString(message, text, size, kCFStringEncodingUTF8)) {
        free(text);
        text = NULL;
    }
    CFRelease(message);
    return text;
}
*/
import "C"

import (
	"context"
	"fmt"
	"unsafe"
)

// Status codes of the Security framework.
const (
	statusSuccess      = 0
	statusItemNotFound = -25300
	statusUserCanceled = -128
)

// Keychain keeps secret values as generic passwords in the Keychain of macOS
// (SEC-004, SPECS Appendix C.3). It is safe for concurrent use.
type Keychain struct{}

// NewSystem returns the secret store of the operating system: the Keychain
// (SEC-004).
func NewSystem() Store {
	return Keychain{}
}

// Get implements Store.
func (Keychain) Get(_ context.Context, address Address) (string, bool, error) {
	account := C.CString(address.String())
	defer C.free(unsafe.Pointer(account))
	var value *C.char
	var length C.size_t
	status := C.alvissKeychainGet(account, C.size_t(len(address.String())), &value, &length)
	if value != nil {
		defer C.free(unsafe.Pointer(value))
	}
	switch status {
	case statusSuccess:
		return C.GoStringN(value, C.int(length)), true, nil
	case statusItemNotFound:
		return "", false, nil
	}
	return "", false, keychainError(status)
}

// Set implements Store.
func (Keychain) Set(_ context.Context, address Address, label Label, value string) error {
	account := C.CString(address.String())
	defer C.free(unsafe.Pointer(account))
	title := C.CString(label.String())
	defer C.free(unsafe.Pointer(title))
	data := C.CString(value)
	defer C.free(unsafe.Pointer(data))
	status := C.alvissKeychainSet(account, C.size_t(len(address.String())), title, C.size_t(len(label.String())), data, C.size_t(len(value)))
	if status != statusSuccess {
		return keychainError(status)
	}
	return nil
}

// Delete implements Store.
func (Keychain) Delete(_ context.Context, address Address) error {
	account := C.CString(address.String())
	defer C.free(unsafe.Pointer(account))
	status := C.alvissKeychainDelete(account, C.size_t(len(address.String())))
	if status != statusSuccess && status != statusItemNotFound {
		return keychainError(status)
	}
	return nil
}

func keychainError(status C.OSStatus) error {
	if status == statusUserCanceled {
		return ErrCancelled
	}
	message := C.alvissKeychainMessage(status)
	if message == nil {
		return fmt.Errorf("Keychain error %d", int(status))
	}
	defer C.free(unsafe.Pointer(message))
	return fmt.Errorf("Keychain error %d: %s", int(status), C.GoString(message))
}
