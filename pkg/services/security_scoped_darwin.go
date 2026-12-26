//go:build darwin && cgo

package services

// Security-scoped bookmarks let a sandboxed (Mac App Store) build keep read
// access to a file the user chose in an NSOpenPanel, across launches. Without
// them the sandbox denies every later open with EPERM ("operation not
// permitted"). Bookmarks are app-scoped, which requires the
// com.apple.security.files.bookmarks.app-scope entitlement.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static NSMutableDictionary<NSNumber*, NSURL*> *yourql_bm_urls(void) {
    static NSMutableDictionary<NSNumber*, NSURL*> *d = nil;
    static dispatch_once_t once;
    dispatch_once(&once, ^{ d = [NSMutableDictionary dictionary]; });
    return d;
}
static long long yourql_bm_seq = 1;

// Returns 0 on success and fills outData/outLen with the bookmark bytes.
static int yourql_bookmark_create(const char *path, void **outData, size_t *outLen, char **outErr) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        NSError *err = nil;
        NSData *data = [url bookmarkDataWithOptions:NSURLBookmarkCreationWithSecurityScope
                     includingResourceValuesForKeys:nil
                                      relativeToURL:nil
                                              error:&err];
        if (data == nil) {
            if (outErr) *outErr = strdup(err ? [[err localizedDescription] UTF8String] : "bookmark creation failed");
            return 1;
        }
        void *buf = malloc(data.length ? data.length : 1);
        memcpy(buf, data.bytes, data.length);
        *outData = buf;
        *outLen = data.length;
        return 0;
    }
}

// Resolves a bookmark and begins security-scoped access. Returns a handle (>0)
// plus the resolved path; the caller must call yourql_bookmark_stop(handle).
static long long yourql_bookmark_start(const void *bytes, size_t len, char **outPath, char **outErr) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:bytes length:len];
        BOOL stale = NO;
        NSError *err = nil;
        NSURL *url = [NSURL URLByResolvingBookmarkData:data
                                               options:NSURLBookmarkResolutionWithSecurityScope
                                         relativeToURL:nil
                                   bookmarkDataIsStale:&stale
                                                 error:&err];
        if (url == nil) {
            if (outErr) *outErr = strdup(err ? [[err localizedDescription] UTF8String] : "bookmark resolution failed");
            return 0;
        }
        if (![url startAccessingSecurityScopedResource]) {
            if (outErr) *outErr = strdup("startAccessingSecurityScopedResource failed");
            return 0;
        }
        long long h = yourql_bm_seq++;
        yourql_bm_urls()[@(h)] = url;
        if (outPath) *outPath = strdup([[url path] fileSystemRepresentation]);
        return h;
    }
}

static void yourql_bookmark_stop(long long handle) {
    @autoreleasepool {
        NSURL *url = yourql_bm_urls()[@(handle)];
        if (url != nil) {
            [url stopAccessingSecurityScopedResource];
            [yourql_bm_urls() removeObjectForKey:@(handle)];
        }
    }
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// CreateFileBookmark builds an app-scoped security-scoped bookmark for path.
// The process must currently have access to the file (i.e. the user just chose
// it in an open panel) for this to succeed.
func CreateFileBookmark(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("no path given")
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))

	var data unsafe.Pointer
	var n C.size_t
	var cerr *C.char
	if rc := C.yourql_bookmark_create(cpath, &data, &n, &cerr); rc != 0 {
		msg := "unknown error"
		if cerr != nil {
			msg = C.GoString(cerr)
			C.free(unsafe.Pointer(cerr))
		}
		return nil, fmt.Errorf("create security-scoped bookmark: %s", msg)
	}
	defer C.free(data)
	return C.GoBytes(data, C.int(n)), nil
}

// StartFileAccess resolves a bookmark and begins security-scoped access,
// returning the resolved path and a stop function that must be called when the
// caller is done with the file.
func StartFileAccess(bookmark []byte) (string, func(), error) {
	if len(bookmark) == 0 {
		return "", nil, fmt.Errorf("empty bookmark")
	}
	var cpath *C.char
	var cerr *C.char
	h := C.yourql_bookmark_start(unsafe.Pointer(&bookmark[0]), C.size_t(len(bookmark)), &cpath, &cerr)
	if h == 0 {
		msg := "unknown error"
		if cerr != nil {
			msg = C.GoString(cerr)
			C.free(unsafe.Pointer(cerr))
		}
		return "", nil, fmt.Errorf("resolve security-scoped bookmark: %s", msg)
	}
	path := C.GoString(cpath)
	C.free(unsafe.Pointer(cpath))
	stop := func() { C.yourql_bookmark_stop(h) }
	return path, stop, nil
}
