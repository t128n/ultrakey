#import <Foundation/Foundation.h>
#import <ServiceManagement/ServiceManagement.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdio.h>
#include <string.h>

int uk_login_status(void) {
    if (@available(macOS 13.0, *)) {
        SMAppService *service = [SMAppService mainAppService];
        switch (service.status) {
        case SMAppServiceStatusEnabled:
            return 1;
        case SMAppServiceStatusRequiresApproval:
            return 2;
        case SMAppServiceStatusNotRegistered:
        case SMAppServiceStatusNotFound:
            return 0;
        }
    }
    return 0;
}

static void copy_error(NSError *error, char *errbuf, size_t errlen) {
    if (errbuf == NULL || errlen == 0) {
        return;
    }
    const char *msg = "SMAppService request failed";
    if (error != nil && error.localizedDescription != nil) {
        msg = error.localizedDescription.UTF8String;
    }
    snprintf(errbuf, errlen, "%s", msg);
}

int uk_login_set(int enable, char *errbuf, size_t errlen) {
    if (errbuf != NULL && errlen > 0) {
        errbuf[0] = '\0';
    }
    if (@available(macOS 13.0, *)) {
        SMAppService *service = [SMAppService mainAppService];
        NSError *error = nil;
        BOOL ok;
        if (enable) {
            ok = [service registerAndReturnError:&error];
        } else {
            ok = [service unregisterAndReturnError:&error];
        }
        if (!ok) {
            copy_error(error, errbuf, errlen);
            return -1;
        }
        return 0;
    }
    snprintf(errbuf, errlen, "Launch at login requires macOS 13 or newer");
    return -1;
}
