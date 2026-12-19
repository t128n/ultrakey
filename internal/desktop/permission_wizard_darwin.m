#import <Cocoa/Cocoa.h>
#import <ApplicationServices/ApplicationServices.h>
#include <math.h>

// MARK: - Draggable app icon

@interface UKPermissionIconView : NSView <NSDraggingSource>
@property (nonatomic, strong) NSImage *icon;
@property (nonatomic, strong) NSURL *fileURL;
@property (nonatomic, copy) NSString *caption;
@property (nonatomic, assign) NSPoint downPoint;
@property (nonatomic, assign) BOOL dragging;
@end

@implementation UKPermissionIconView

- (BOOL)acceptsFirstMouse:(NSEvent *)event {
    (void)event;
    return YES;
}

- (BOOL)mouseDownCanMoveWindow {
    return NO;
}

- (void)resetCursorRects {
    [self addCursorRect:self.bounds cursor:[NSCursor openHandCursor]];
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    NSRect bounds = NSInsetRect(self.bounds, 0.5, 0.5);
    NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:bounds xRadius:8 yRadius:8];
    [[NSColor controlBackgroundColor] setFill];
    [path fill];
    [[NSColor separatorColor] setStroke];
    [path setLineWidth:1.0];
    [path stroke];

    const CGFloat iconSize = 54.0;
    NSRect iconRect = NSMakeRect((NSWidth(self.bounds) - iconSize) / 2.0,
                                 NSHeight(self.bounds) - 14.0 - iconSize,
                                 iconSize, iconSize);
    if (self.icon != nil) {
        [self.icon drawInRect:iconRect
                     fromRect:NSZeroRect
                    operation:NSCompositingOperationSourceOver
                     fraction:1.0
               respectFlipped:YES
                        hints:nil];
    }

    NSDictionary *attrs = @{
        NSFontAttributeName: [NSFont systemFontOfSize:11 weight:NSFontWeightMedium],
        NSForegroundColorAttributeName: [NSColor secondaryLabelColor],
    };
    NSSize textSize = [self.caption sizeWithAttributes:attrs];
    [self.caption drawAtPoint:NSMakePoint((NSWidth(self.bounds) - textSize.width) / 2.0, 10.0)
               withAttributes:attrs];
}

- (void)mouseDown:(NSEvent *)event {
    self.downPoint = [event locationInWindow];
    self.dragging = NO;
}

- (void)mouseDragged:(NSEvent *)event {
    if (self.dragging) {
        return;
    }
    NSPoint point = [event locationInWindow];
    if (hypot(point.x - self.downPoint.x, point.y - self.downPoint.y) < 3.0) {
        return;
    }
    self.dragging = YES;
    [self beginDragWithEvent:event];
}

- (void)mouseUp:(NSEvent *)event {
    (void)event;
    self.dragging = NO;
}

- (void)beginDragWithEvent:(NSEvent *)event {
    NSURL *url = self.fileURL;
    if (url == nil) {
        return;
    }
    NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
    [item setString:[url absoluteString] forType:NSPasteboardTypeFileURL];
    [item setPropertyList:@[url.path] forType:@"NSFilenamesPboardType"];

    NSDraggingItem *dragItem = [[NSDraggingItem alloc] initWithPasteboardWriter:item];
    const CGFloat iconSize = 58.0;
    NSRect frame = NSMakeRect((NSWidth(self.bounds) - iconSize) / 2.0,
                              NSHeight(self.bounds) - 14.0 - iconSize,
                              iconSize, iconSize);
    dragItem.draggingFrame = frame;
    NSImage *image = self.icon ?: [NSImage imageNamed:NSImageNameApplicationIcon];
    dragItem.imageComponentsProvider = ^NSArray<NSDraggingImageComponent *> *(void) {
        NSDraggingImageComponent *component = [NSDraggingImageComponent draggingImageComponentWithKey:NSDraggingImageComponentIconKey];
        component.contents = image;
        component.frame = NSMakeRect(0, 0, iconSize, iconSize);
        return @[component];
    };
    [self beginDraggingSessionWithItems:@[dragItem] event:event source:self];
}

- (NSDragOperation)draggingSession:(NSDraggingSession *)session
    sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
    (void)session;
    (void)context;
    return NSDragOperationCopy;
}

- (void)draggingSession:(NSDraggingSession *)session
    endedAtPoint:(NSPoint)screenPoint
    operation:(NSDragOperation)operation {
    (void)session;
    (void)screenPoint;
    (void)operation;
    self.dragging = NO;
}

@end

// MARK: - Rounded panel background

@interface UKPermissionWellView : NSView
@end

@implementation UKPermissionWellView

- (BOOL)mouseDownCanMoveWindow {
    return NO;
}

- (void)drawRect:(NSRect)dirtyRect {
    (void)dirtyRect;
    NSRect bounds = NSInsetRect(self.bounds, 0.5, 0.5);
    NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:bounds xRadius:10 yRadius:10];
    [[NSColor controlBackgroundColor] setFill];
    [path fill];
    [[NSColor separatorColor] setStroke];
    [path setLineWidth:1.0];
    [path stroke];
}

@end

// MARK: - Wizard controller

@interface UKPermissionWizard : NSObject
@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) NSTextField *titleLabel;
@property (nonatomic, strong) NSTextField *bodyLabel;
@property (nonatomic, strong) NSTextField *wellTitle;
@property (nonatomic, strong) NSTextField *wellDetail;
@property (nonatomic, strong) NSTextField *statusLabel;
@property (nonatomic, strong) UKPermissionIconView *dragView;
@property (nonatomic, strong) NSProgressIndicator *spinner;
@property (nonatomic, assign) NSInteger kind;
@property (nonatomic, copy) NSString *paneURL;
@end

@implementation UKPermissionWizard

- (NSImage *)appIcon {
    NSImage *icon = [NSApp applicationIconImage];
    if (icon == nil) {
        icon = [NSImage imageNamed:NSImageNameApplicationIcon];
    }
    return icon;
}

- (NSURL *)appBundleURL {
    NSURL *url = [NSBundle mainBundle].bundleURL;
    if ([[url pathExtension] isEqualToString:@"app"]) {
        return url;
    }
    NSURL *cursor = [NSBundle mainBundle].executableURL;
    while (cursor != nil) {
        if ([[cursor pathExtension] isEqualToString:@"app"]) {
            return cursor;
        }
        cursor = [cursor URLByDeletingLastPathComponent];
    }
    return url ?: [NSBundle mainBundle].executableURL;
}

- (NSTextField *)labelWithString:(NSString *)text font:(NSFont *)font color:(NSColor *)color {
    NSTextField *label = [NSTextField labelWithString:text];
    label.font = font;
    label.textColor = color;
    label.translatesAutoresizingMaskIntoConstraints = NO;
    return label;
}

- (void)ensureWindow {
    if (self.window != nil) {
        return;
    }
    NSWindowStyleMask mask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskFullSizeContentView;
    NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 540, 460)
                                                  styleMask:mask
                                                    backing:NSBackingStoreBuffered
                                                      defer:NO];
    window.title = @"Ultrakey Setup";
    window.titleVisibility = NSWindowTitleHidden;
    window.titlebarAppearsTransparent = YES;
    window.movableByWindowBackground = NO;
    window.releasedWhenClosed = NO;
    window.level = NSFloatingWindowLevel;
    window.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
    window.backgroundColor = [NSColor windowBackgroundColor];
    self.window = window;

    NSImageView *iconView = [[NSImageView alloc] initWithFrame:NSZeroRect];
    iconView.translatesAutoresizingMaskIntoConstraints = NO;
    iconView.image = [self appIcon];
    iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
    [iconView.widthAnchor constraintEqualToConstant:84].active = YES;
    [iconView.heightAnchor constraintEqualToConstant:84].active = YES;

    self.titleLabel = [self labelWithString:@""
                                      font:[NSFont systemFontOfSize:20 weight:NSFontWeightSemibold]
                                     color:[NSColor labelColor]];
    self.titleLabel.alignment = NSTextAlignmentCenter;

    self.bodyLabel = [self labelWithString:@""
                                      font:[NSFont systemFontOfSize:13]
                                     color:[NSColor secondaryLabelColor]];
    self.bodyLabel.alignment = NSTextAlignmentCenter;
    self.bodyLabel.lineBreakMode = NSLineBreakByWordWrapping;
    self.bodyLabel.maximumNumberOfLines = 0;
    self.bodyLabel.preferredMaxLayoutWidth = 420;
    [self.bodyLabel.widthAnchor constraintLessThanOrEqualToConstant:420].active = YES;

    UKPermissionWellView *well = [[UKPermissionWellView alloc] initWithFrame:NSZeroRect];
    well.translatesAutoresizingMaskIntoConstraints = NO;
    [well.widthAnchor constraintEqualToConstant:440].active = YES;
    [well.heightAnchor constraintEqualToConstant:128].active = YES;

    self.dragView = [[UKPermissionIconView alloc] initWithFrame:NSZeroRect];
    self.dragView.translatesAutoresizingMaskIntoConstraints = NO;
    self.dragView.caption = @"Ultrakey";
    self.dragView.icon = [self appIcon];
    self.dragView.fileURL = [self appBundleURL];
    [well addSubview:self.dragView];
    [self.dragView.leadingAnchor constraintEqualToAnchor:well.leadingAnchor constant:18].active = YES;
    [self.dragView.centerYAnchor constraintEqualToAnchor:well.centerYAnchor].active = YES;
    [self.dragView.widthAnchor constraintEqualToConstant:108].active = YES;
    [self.dragView.heightAnchor constraintEqualToConstant:108].active = YES;

    self.wellTitle = [self labelWithString:@"Drag Ultrakey"
                                      font:[NSFont systemFontOfSize:13 weight:NSFontWeightSemibold]
                                     color:[NSColor labelColor]];
    self.wellDetail = [self labelWithString:@""
                                       font:[NSFont systemFontOfSize:12]
                                      color:[NSColor secondaryLabelColor]];
    self.wellDetail.lineBreakMode = NSLineBreakByWordWrapping;
    self.wellDetail.maximumNumberOfLines = 0;
    self.wellDetail.preferredMaxLayoutWidth = 270;
    [self.wellDetail.widthAnchor constraintLessThanOrEqualToConstant:270].active = YES;

    NSStackView *wellText = [NSStackView stackViewWithViews:@[self.wellTitle, self.wellDetail]];
    wellText.orientation = NSUserInterfaceLayoutOrientationVertical;
    wellText.alignment = NSLayoutAttributeLeading;
    wellText.spacing = 3;
    wellText.translatesAutoresizingMaskIntoConstraints = NO;
    [well addSubview:wellText];
    [wellText.leadingAnchor constraintEqualToAnchor:self.dragView.trailingAnchor constant:14].active = YES;
    [wellText.trailingAnchor constraintLessThanOrEqualToAnchor:well.trailingAnchor constant:-18].active = YES;
    [wellText.centerYAnchor constraintEqualToAnchor:well.centerYAnchor].active = YES;

    self.spinner = [[NSProgressIndicator alloc] initWithFrame:NSZeroRect];
    self.spinner.style = NSProgressIndicatorStyleSpinning;
    self.spinner.controlSize = NSControlSizeSmall;
    self.spinner.displayedWhenStopped = NO;
    self.spinner.translatesAutoresizingMaskIntoConstraints = NO;
    [self.spinner.widthAnchor constraintEqualToConstant:16].active = YES;
    [self.spinner.heightAnchor constraintEqualToConstant:16].active = YES;
    self.statusLabel = [self labelWithString:@"Waiting for permission…"
                                        font:[NSFont systemFontOfSize:12]
                                       color:[NSColor secondaryLabelColor]];
    NSStackView *statusRow = [NSStackView stackViewWithViews:@[self.spinner, self.statusLabel]];
    statusRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    statusRow.alignment = NSLayoutAttributeCenterY;
    statusRow.spacing = 8;
    statusRow.translatesAutoresizingMaskIntoConstraints = NO;

    NSButton *openButton = [NSButton buttonWithTitle:@"Open System Settings"
                                              target:self
                                              action:@selector(openSettings)];
    openButton.bezelStyle = NSBezelStyleRounded;
    openButton.keyEquivalent = @"\r";
    NSButton *closeButton = [NSButton buttonWithTitle:@"Close"
                                               target:self
                                               action:@selector(closeWizard)];
    closeButton.bezelStyle = NSBezelStyleRounded;
    closeButton.keyEquivalent = @"\x1b";
    NSStackView *buttonRow = [NSStackView stackViewWithViews:@[openButton, closeButton]];
    buttonRow.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    buttonRow.alignment = NSLayoutAttributeCenterY;
    buttonRow.spacing = 10;
    buttonRow.translatesAutoresizingMaskIntoConstraints = NO;

    NSStackView *stack = [NSStackView stackViewWithViews:@[
        iconView, self.titleLabel, self.bodyLabel, well, statusRow, buttonRow
    ]];
    stack.orientation = NSUserInterfaceLayoutOrientationVertical;
    stack.alignment = NSLayoutAttributeCenterX;
    stack.spacing = 12;
    stack.edgeInsets = NSEdgeInsetsMake(36, 32, 22, 32);
    stack.translatesAutoresizingMaskIntoConstraints = NO;
    [stack setCustomSpacing:14 afterView:iconView];
    [stack setCustomSpacing:6 afterView:self.titleLabel];
    [stack setCustomSpacing:18 afterView:self.bodyLabel];
    [stack setCustomSpacing:14 afterView:well];

    [window.contentView addSubview:stack];
    [stack.leadingAnchor constraintEqualToAnchor:window.contentView.leadingAnchor].active = YES;
    [stack.trailingAnchor constraintEqualToAnchor:window.contentView.trailingAnchor].active = YES;
    [stack.topAnchor constraintEqualToAnchor:window.contentView.topAnchor].active = YES;
    [stack.bottomAnchor constraintEqualToAnchor:window.contentView.bottomAnchor].active = YES;
}

- (void)configureForKind:(NSInteger)kind {
    self.kind = kind;
    if (kind == 0) {
        self.titleLabel.stringValue = @"Enable Accessibility";
        self.bodyLabel.stringValue = @"Ultrakey needs Accessibility access to remap Caps Lock.";
        self.wellDetail.stringValue = @"Drop it into the Accessibility list in System Settings, then switch it on.";
        self.paneURL = @"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility";
    } else {
        self.titleLabel.stringValue = @"Enable Input Monitoring";
        self.bodyLabel.stringValue = @"Ultrakey needs Input Monitoring access for its keyboard event tap.";
        self.wellDetail.stringValue = @"Drop it into the Input Monitoring list in System Settings, then switch it on.";
        self.paneURL = @"x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent";
    }
    self.statusLabel.stringValue = @"Waiting for permission…";
}

- (void)showKind:(NSInteger)kind {
    [self ensureWindow];
    [self configureForKind:kind];
    self.dragView.icon = [self appIcon];
    self.dragView.fileURL = [self appBundleURL];
    [self.spinner startAnimation:nil];
    [self openSettings];
    [NSApp activateIgnoringOtherApps:YES];
    [self.window center];
    [self.window makeKeyAndOrderFront:nil];
    [self.window orderFrontRegardless];
}

- (void)hide {
    [self.spinner stopAnimation:nil];
    [self.window orderOut:nil];
}

- (void)openSettings {
    NSURL *url = [NSURL URLWithString:self.paneURL];
    if (url != nil) {
        [[NSWorkspace sharedWorkspace] openURL:url];
    }
}

- (void)closeWizard {
    [self hide];
}

@end

static UKPermissionWizard *gWizard = nil;

void uk_wizard_show(int kind) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gWizard == nil) {
            gWizard = [[UKPermissionWizard alloc] init];
        }
        [gWizard showKind:(NSInteger)kind];
    });
}

void uk_wizard_hide(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gWizard != nil) {
            [gWizard hide];
        }
    });
}
