//go:build darwin && cgo

#include "bridge.h"
#include "_cgo_export.h"

#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <CoreGraphics/CoreGraphics.h>
#include <IOKit/hid/IOHIDManager.h>
#include <IOKit/hid/IOHIDKeys.h>
#include <IOKit/hid/IOHIDUsageTables.h>
#include <IOKit/hid/IOHIDValue.h>
#include <IOKit/hid/IOHIDElement.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/hidsystem/IOHIDLib.h>
#include <IOKit/hidsystem/IOHIDParameter.h>
#include <IOKit/hidsystem/IOHIDEventSystemClient.h>
#include <IOKit/hidsystem/IOHIDServiceClient.h>
#include <fcntl.h>
#include <stdlib.h>
#include <unistd.h>

/* Apple's UserKeyMapping encoding: usage page in bits 32..47, usage in bits
   0..15. Caps Lock (page 0x07, usage 0x39) is remapped to F19 (usage 0x6E)
   so macOS never latches Caps Lock or toggles its LED while Ultrakey owns the
   key. The event tap then swallows F19 and drives the shared engine. */
#define UK_HID_KEYBOARD_USAGE(usage) (0x0000000700000000ULL | (uint64_t)(usage))
#define UK_HID_CAPS_LOCK_USAGE UK_HID_KEYBOARD_USAGE(0x39)
#define UK_HID_F19_USAGE UK_HID_KEYBOARD_USAGE(0x6E)

#define UK_ACTION_DROP 0

/* The Go helpers mirror these SDK constants; fail the build on drift. */
_Static_assert(kCGEventKeyDown == 10, "kCGEventKeyDown drift");
_Static_assert(kCGEventKeyUp == 11, "kCGEventKeyUp drift");
_Static_assert(kCGEventFlagsChanged == 12, "kCGEventFlagsChanged drift");
_Static_assert((uint32_t)kCGEventTapDisabledByTimeout == 0xFFFFFFFEu,
               "kCGEventTapDisabledByTimeout drift");
_Static_assert((uint32_t)kCGEventTapDisabledByUserInput == 0xFFFFFFFFu,
               "kCGEventTapDisabledByUserInput drift");
_Static_assert(kCGEventSourceStateHIDSystemState == 1,
               "kCGEventSourceStateHIDSystemState drift");
_Static_assert(kCGEventFlagMaskAlphaShift == 0x00010000u,
               "kCGEventFlagMaskAlphaShift drift");
_Static_assert(kCGEventFlagMaskShift == 0x00020000u,
               "kCGEventFlagMaskShift drift");
_Static_assert(kCGEventFlagMaskControl == 0x00040000u,
               "kCGEventFlagMaskControl drift");
_Static_assert(kCGEventFlagMaskAlternate == 0x00080000u,
               "kCGEventFlagMaskAlternate drift");
_Static_assert(kCGEventFlagMaskCommand == 0x00100000u,
               "kCGEventFlagMaskCommand drift");

struct UKHID {
    int64_t id;
    IOHIDManagerRef manager;
    CFRunLoopRef runloop;
};

struct UKTap {
    int64_t id;
    int64_t user_data_tag;
    CFMachPortRef port;
    CFRunLoopSourceRef loop_source;
    CFRunLoopRef runloop;
    CGEventSourceRef source;
    int wake_fds[2];
    CFSocketRef wake_socket;
    CFRunLoopSourceRef wake_source;
};

static void uk_set_nonblock(int fd) {
    int flags = fcntl(fd, F_GETFL, 0);
    if (flags >= 0) {
        fcntl(fd, F_SETFL, flags | O_NONBLOCK);
    }
}

static void uk_wake_callback(CFSocketRef socket, CFSocketCallBackType type,
                             CFDataRef address, const void *data,
                             void *info) {
    (void)socket;
    (void)type;
    (void)address;
    (void)data;
    UKTap *tap = (UKTap *)info;
    if (tap == NULL) {
        return;
    }
    char buf[64];
    while (tap->wake_fds[0] >= 0 &&
           read(tap->wake_fds[0], buf, sizeof(buf)) > 0) {
    }
    if (tap->runloop != NULL) {
        CFRunLoopStop(tap->runloop);
    }
}

static CGEventRef uk_tap_callback(CGEventTapProxy proxy, CGEventType type,
                                  CGEventRef event, void *userInfo) {
    (void)proxy;
    UKTap *tap = (UKTap *)userInfo;
    if (tap == NULL) {
        return event;
    }
    if (type == kCGEventTapDisabledByTimeout ||
        type == kCGEventTapDisabledByUserInput) {
        ukGoTapDisabled(tap->id, (uint32_t)type);
        return event;
    }
    if (event == NULL) {
        return NULL;
    }

    int64_t keycode =
        CGEventGetIntegerValueField(event, kCGKeyboardEventKeycode);
    uint64_t flags = (uint64_t)CGEventGetFlags(event);
    int64_t autorepeat =
        CGEventGetIntegerValueField(event, kCGKeyboardEventAutorepeat);
    int64_t user_data =
        CGEventGetIntegerValueField(event, kCGEventSourceUserData);
    int64_t source_state =
        CGEventGetIntegerValueField(event, kCGEventSourceStateID);

    int32_t action = ukGoTapEvent(
        tap->id, (uint32_t)type, (uint16_t)keycode, flags,
        (int32_t)autorepeat, user_data, (int32_t)source_state, (void *)event);
    if (action == UK_ACTION_DROP) {
        return NULL;
    }
    /* actionPass and actionModified both deliver the original event; modified
       events already had their flags set through uk_event_set_flags. */
    return event;
}

int uk_ax_is_process_trusted(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

uint64_t uk_hid_flags(void) {
    return (uint64_t)CGEventSourceFlagsState(kCGEventSourceStateHIDSystemState);
}

int uk_hid_key_state(uint16_t keycode) {
    return CGEventSourceKeyState(kCGEventSourceStateHIDSystemState,
                                 (CGKeyCode)keycode)
               ? 1
               : 0;
}

UKTap *uk_tap_create(int64_t tap_id, int64_t user_data_tag) {
    UKTap *tap = (UKTap *)calloc(1, sizeof(UKTap));
    if (tap == NULL) {
        return NULL;
    }
    tap->id = tap_id;
    tap->user_data_tag = user_data_tag;
    tap->wake_fds[0] = -1;
    tap->wake_fds[1] = -1;

    /* Synthetic outputs use the combined-session state table (the documented
       choice for posting from within a login session) and are tagged. Queries
       of physical state use the separate HID system state table. */
    tap->source = CGEventSourceCreate(kCGEventSourceStateCombinedSessionState);
    if (tap->source == NULL) {
        free(tap);
        return NULL;
    }
    CGEventSourceSetUserData(tap->source, user_data_tag);

    CGEventMask mask = CGEventMaskBit(kCGEventKeyDown) |
                       CGEventMaskBit(kCGEventKeyUp) |
                       CGEventMaskBit(kCGEventFlagsChanged);
    tap->port = CGEventTapCreate(kCGSessionEventTap,
                                 kCGHeadInsertEventTap,
                                 kCGEventTapOptionDefault, mask,
                                 uk_tap_callback, tap);
    if (tap->port == NULL) {
        CFRelease(tap->source);
        free(tap);
        return NULL;
    }

    tap->loop_source =
        CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap->port, 0);
    if (tap->loop_source == NULL) {
        CFRelease(tap->port);
        CFRelease(tap->source);
        free(tap);
        return NULL;
    }

    if (pipe(tap->wake_fds) != 0) {
        tap->wake_fds[0] = -1;
        tap->wake_fds[1] = -1;
        CFRelease(tap->loop_source);
        CFRelease(tap->port);
        CFRelease(tap->source);
        free(tap);
        return NULL;
    }
    uk_set_nonblock(tap->wake_fds[0]);
    uk_set_nonblock(tap->wake_fds[1]);
    CFSocketContext wake_ctx = {0, tap, NULL, NULL, NULL};
    tap->wake_socket = CFSocketCreateWithNative(
        kCFAllocatorDefault, tap->wake_fds[0], kCFSocketReadCallBack,
        uk_wake_callback, &wake_ctx);
    if (tap->wake_socket == NULL) {
        close(tap->wake_fds[0]);
        close(tap->wake_fds[1]);
        tap->wake_fds[0] = -1;
        tap->wake_fds[1] = -1;
        CFRelease(tap->loop_source);
        CFRelease(tap->port);
        CFRelease(tap->source);
        free(tap);
        return NULL;
    }
    tap->wake_source = CFSocketCreateRunLoopSource(kCFAllocatorDefault,
                                                   tap->wake_socket, 0);
    if (tap->wake_source == NULL) {
        CFSocketInvalidate(tap->wake_socket);
        CFRelease(tap->wake_socket);
        close(tap->wake_fds[1]);
        tap->wake_fds[0] = -1;
        tap->wake_fds[1] = -1;
        CFRelease(tap->loop_source);
        CFRelease(tap->port);
        CFRelease(tap->source);
        free(tap);
        return NULL;
    }

    tap->runloop = CFRunLoopGetCurrent();
    CFRetain(tap->runloop);
    CFRunLoopAddSource(tap->runloop, tap->loop_source, kCFRunLoopCommonModes);
    CFRunLoopAddSource(tap->runloop, tap->wake_source, kCFRunLoopCommonModes);
    return tap;
}

void uk_tap_destroy(UKTap *tap) {
    if (tap == NULL) {
        return;
    }
    if (tap->port != NULL) {
        CGEventTapEnable(tap->port, false);
    }
    if (tap->runloop != NULL && tap->loop_source != NULL) {
        CFRunLoopRemoveSource(tap->runloop, tap->loop_source,
                              kCFRunLoopCommonModes);
    }
    if (tap->runloop != NULL && tap->wake_source != NULL) {
        CFRunLoopRemoveSource(tap->runloop, tap->wake_source,
                              kCFRunLoopCommonModes);
    }
    if (tap->wake_source != NULL) {
        CFRelease(tap->wake_source);
    }
    if (tap->wake_socket != NULL) {
        CFSocketInvalidate(tap->wake_socket);
        CFRelease(tap->wake_socket);
        tap->wake_fds[0] = -1;
    }
    if (tap->wake_fds[0] >= 0) {
        close(tap->wake_fds[0]);
    }
    if (tap->wake_fds[1] >= 0) {
        close(tap->wake_fds[1]);
    }
    if (tap->loop_source != NULL) {
        CFRelease(tap->loop_source);
    }
    if (tap->port != NULL) {
        CFRelease(tap->port);
    }
    if (tap->source != NULL) {
        CFRelease(tap->source);
    }
    if (tap->runloop != NULL) {
        CFRelease(tap->runloop);
    }
    free(tap);
}

void uk_tap_enable(UKTap *tap, int enable) {
    if (tap != NULL && tap->port != NULL) {
        CGEventTapEnable(tap->port, enable != 0);
    }
}

void uk_tap_run(UKTap *tap) {
    if (tap == NULL || tap->runloop == NULL) {
        return;
    }
    CFRunLoopRun();
}

void uk_tap_wake(UKTap *tap) {
    if (tap == NULL || tap->wake_fds[1] < 0) {
        return;
    }
    const char byte = 1;
    ssize_t written = write(tap->wake_fds[1], &byte, 1);
    (void)written;
}

int uk_tap_post_key(UKTap *tap, uint16_t keycode, int down) {
    if (tap == NULL || tap->source == NULL) {
        return 0;
    }
    CGEventRef event = CGEventCreateKeyboardEvent(
        tap->source, (CGKeyCode)keycode, down != 0);
    if (event == NULL) {
        return 0;
    }
    CGEventSetIntegerValueField(event, kCGEventSourceUserData,
                                tap->user_data_tag);
    /* Post at the session tap location; the event passes through this tap and
       is recognized by its tag and returned unchanged. */
    CGEventPost(kCGSessionEventTap, event);
    CFRelease(event);
    return 1;
}

void uk_event_set_flags(void *event, uint64_t flags) {
    if (event == NULL) {
        return;
    }
    CGEventSetFlags((CGEventRef)event, (CGEventFlags)flags);
}

extern void ukGoHIDDevicesChanged(int64_t tap_id);

static void uk_hid_device_callback(void *context, IOReturn result,
                                   void *sender, IOHIDDeviceRef device) {
    (void)result;
    (void)sender;
    (void)device;
    UKHID *hid = (UKHID *)context;
    if (hid != NULL) {
        ukGoHIDDevicesChanged(hid->id);
    }
}

UKHID *uk_hid_create(int64_t tap_id, int *err_out) {
    if (err_out != NULL) {
        *err_out = 0;
    }
    UKHID *hid = (UKHID *)calloc(1, sizeof(UKHID));
    if (hid == NULL) {
        return NULL;
    }
    hid->id = tap_id;
    IOHIDManagerRef manager = IOHIDManagerCreate(kCFAllocatorDefault, kIOHIDOptionsTypeNone);
    if (manager == NULL) {
        free(hid);
        return NULL;
    }
    hid->manager = manager;

    int page = kHIDPage_GenericDesktop;
    int usage = kHIDUsage_GD_Keyboard;
    CFNumberRef pageNumber = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &page);
    CFNumberRef usageNumber = CFNumberCreate(kCFAllocatorDefault, kCFNumberIntType, &usage);
    if (pageNumber == NULL || usageNumber == NULL) {
        if (pageNumber != NULL) CFRelease(pageNumber);
        if (usageNumber != NULL) CFRelease(usageNumber);
        CFRelease(manager);
        free(hid);
        return NULL;
    }
    const void *keys[2] = { CFSTR(kIOHIDDeviceUsagePageKey), CFSTR(kIOHIDDeviceUsageKey) };
    const void *values[2] = { pageNumber, usageNumber };
    CFDictionaryRef matching = CFDictionaryCreate(kCFAllocatorDefault, keys, values, 2,
                                                  &kCFTypeDictionaryKeyCallBacks,
                                                  &kCFTypeDictionaryValueCallBacks);
    CFRelease(pageNumber);
    CFRelease(usageNumber);
    if (matching == NULL) {
        CFRelease(manager);
        free(hid);
        return NULL;
    }
    IOHIDManagerSetDeviceMatching(manager, matching);
    CFRelease(matching);

    IOHIDManagerRegisterDeviceMatchingCallback(manager, uk_hid_device_callback, hid);
    IOHIDManagerRegisterDeviceRemovalCallback(manager, uk_hid_device_callback, hid);
    hid->runloop = CFRunLoopGetCurrent();
    CFRetain(hid->runloop);
    IOHIDManagerScheduleWithRunLoop(manager, hid->runloop, kCFRunLoopCommonModes);
    IOReturn status = IOHIDManagerOpen(manager, kIOHIDOptionsTypeNone);
    if (status != kIOReturnSuccess) {
        if (err_out != NULL) {
            *err_out = (int)status;
        }
        IOHIDManagerUnscheduleFromRunLoop(manager, hid->runloop, kCFRunLoopCommonModes);
        CFRelease(manager);
        CFRelease(hid->runloop);
        free(hid);
        return NULL;
    }
    return hid;
}

void uk_hid_destroy(UKHID *hid) {
    if (hid == NULL) {
        return;
    }
    if (hid->manager != NULL) {
        IOHIDManagerUnscheduleFromRunLoop(hid->manager, hid->runloop, kCFRunLoopCommonModes);
        IOHIDManagerClose(hid->manager, kIOHIDOptionsTypeNone);
        CFRelease(hid->manager);
    }
    if (hid->runloop != NULL) {
        CFRelease(hid->runloop);
    }
    free(hid);
}

int uk_toggle_caps_lock(void) {
    io_service_t service = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("IOHIDSystem"));
    if (service == 0) {
        return -1;
    }
    io_connect_t connection = 0;
    kern_return_t kr = IOServiceOpen(service, mach_task_self(), kIOHIDParamConnectType, &connection);
    IOObjectRelease(service);
    if (kr != KERN_SUCCESS) {
        return -2;
    }
    bool state = false;
    kr = IOHIDGetModifierLockState(connection, kIOHIDCapsLockState, &state);
    if (kr == KERN_SUCCESS) {
        kr = IOHIDSetModifierLockState(connection, kIOHIDCapsLockState, !state);
    }
    IOServiceClose(connection);
    return kr == KERN_SUCCESS ? 0 : -3;
}

int uk_hid_remap_caps(int enable) {
    IOHIDEventSystemClientRef client =
        IOHIDEventSystemClientCreateSimpleClient(kCFAllocatorDefault);
    if (client == NULL) {
        return -1;
    }
    CFArrayRef services = IOHIDEventSystemClientCopyServices(client);
    if (services == NULL) {
        CFRelease(client);
        return -2;
    }

    CFArrayRef mapping = NULL;
    if (enable) {
        uint64_t src_value = UK_HID_CAPS_LOCK_USAGE;
        uint64_t dst_value = UK_HID_F19_USAGE;
        CFNumberRef src = CFNumberCreate(kCFAllocatorDefault,
                                         kCFNumberLongLongType, &src_value);
        CFNumberRef dst = CFNumberCreate(kCFAllocatorDefault,
                                         kCFNumberLongLongType, &dst_value);
        const void *keys[2] = {
            CFSTR("HIDKeyboardModifierMappingSrc"),
            CFSTR("HIDKeyboardModifierMappingDst"),
        };
        const void *values[2] = {src, dst};
        CFDictionaryRef pair = NULL;
        if (src != NULL && dst != NULL) {
            pair = CFDictionaryCreate(kCFAllocatorDefault, keys, values, 2,
                                      &kCFTypeDictionaryKeyCallBacks,
                                      &kCFTypeDictionaryValueCallBacks);
        }
        if (src != NULL) CFRelease(src);
        if (dst != NULL) CFRelease(dst);
        if (pair == NULL) {
            CFRelease(services);
            CFRelease(client);
            return -3;
        }
        const void *items[1] = {pair};
        mapping = CFArrayCreate(kCFAllocatorDefault, items, 1,
                                &kCFTypeArrayCallBacks);
        CFRelease(pair);
        if (mapping == NULL) {
            CFRelease(services);
            CFRelease(client);
            return -3;
        }
    } else {
        mapping = CFArrayCreate(kCFAllocatorDefault, NULL, 0,
                                &kCFTypeArrayCallBacks);
        if (mapping == NULL) {
            CFRelease(services);
            CFRelease(client);
            return -3;
        }
    }

    int applied = 0;
    int failed = 0;
    CFIndex count = CFArrayGetCount(services);
    for (CFIndex i = 0; i < count; i++) {
        IOHIDServiceClientRef service =
            (IOHIDServiceClientRef)CFArrayGetValueAtIndex(services, i);
        if (service == NULL) {
            continue;
        }
        if (!IOHIDServiceClientConformsTo(service, kHIDPage_GenericDesktop,
                                          kHIDUsage_GD_Keyboard)) {
            continue;
        }
        if (IOHIDServiceClientSetProperty(service, CFSTR("UserKeyMapping"),
                                          mapping)) {
            applied++;
        } else {
            failed++;
        }
    }

    CFRelease(mapping);
    CFRelease(services);
    CFRelease(client);

    if (enable) {
        return applied > 0 ? applied : -4;
    }
    return failed > 0 ? -5 : 0;
}

int uk_hid_device_count(UKHID *hid) {
    if (hid == NULL || hid->manager == NULL) {
        return -1;
    }
    CFSetRef devices = IOHIDManagerCopyDevices(hid->manager);
    if (devices == NULL) {
        return 0;
    }
    CFIndex count = CFSetGetCount(devices);
    CFRelease(devices);
    return (int)count;
}
