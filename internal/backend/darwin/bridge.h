//go:build darwin && cgo

#ifndef UK_DARWIN_BRIDGE_H
#define UK_DARWIN_BRIDGE_H

#include <stdint.h>

/* Opaque C-only event tap state. It never stores Go pointers. */
typedef struct UKTap UKTap;
typedef struct UKHID UKHID;

int uk_ax_is_process_trusted(void);
uint64_t uk_hid_flags(void);
int uk_hid_key_state(uint16_t keycode);

UKTap *uk_tap_create(int64_t tap_id, int64_t user_data_tag);
void uk_tap_destroy(UKTap *tap);
void uk_tap_enable(UKTap *tap, int enable);
void uk_tap_run(UKTap *tap);
void uk_tap_wake(UKTap *tap);
int uk_tap_post_key(UKTap *tap, uint16_t keycode, int down);
void uk_event_set_flags(void *event, uint64_t flags);

UKHID *uk_hid_create(int64_t tap_id, int *err_out);
void uk_hid_destroy(UKHID *hid);
int uk_toggle_caps_lock(void);
int uk_hid_remap_caps(int enable);
int uk_hid_device_count(UKHID *hid);

#endif
