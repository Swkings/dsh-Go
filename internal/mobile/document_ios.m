//go:build ios && cgo

#import <QuickLook/QuickLook.h>
#import <UIKit/UIKit.h>
#include <stdbool.h>
#include <stdint.h>

extern bool dsh_document_live(uintptr_t ticket);
extern void dsh_document_complete(uintptr_t ticket, bool ok);

@interface DSHDocument : NSObject <QLPreviewControllerDataSource, QLPreviewControllerDelegate, UIAdaptivePresentationControllerDelegate>
@property(nonatomic) uintptr_t ticket;
@property(nonatomic, strong) NSURL *file;
@property(nonatomic, weak) UIViewController *controller;
@property(nonatomic) BOOL presenting;
@property(nonatomic) BOOL cancelled;
@end

// StageExport serializes native document access. A delayed dismissal or
// cancellation must never finish the next controller's request.
static DSHDocument *activeDocument;

@implementation DSHDocument
- (void)finish:(BOOL)ok {
    if (activeDocument != self) return;
    uintptr_t ticket = self.ticket;
    activeDocument = nil;
    dsh_document_complete(ticket, ok);
}

- (void)cancel {
    self.cancelled = YES;
    if (self.presenting) return;
    UIViewController *host = self.controller.presentingViewController;
    if (!host) {
        [self finish:NO];
        return;
    }
    [host dismissViewControllerAnimated:NO completion:^{ [self finish:NO]; }];
}

- (NSInteger)numberOfPreviewItemsInPreviewController:(QLPreviewController *)controller {
    return 1;
}

- (id<QLPreviewItem>)previewController:(QLPreviewController *)controller previewItemAtIndex:(NSInteger)index {
    return self.file;
}

- (void)previewControllerDidDismiss:(QLPreviewController *)controller {
    [self finish:YES];
}

- (void)presentationControllerDidDismiss:(UIPresentationController *)presentationController {
    [self finish:YES];
}

- (void)showFrom:(UIViewController *)root chooser:(BOOL)chooser {
    UIViewController *controller;
    if (chooser) {
        UIActivityViewController *sheet = [[UIActivityViewController alloc]
            initWithActivityItems:@[self.file] applicationActivities:nil];
        sheet.completionWithItemsHandler = ^(UIActivityType type, BOOL completed, NSArray *items, NSError *error) {
            // Cancellation is not a failure or confirmation of delivery.
            dispatch_async(dispatch_get_main_queue(), ^{ [self finish:error == nil]; });
        };
        UIPopoverPresentationController *popover = sheet.popoverPresentationController;
        popover.sourceView = root.view;
        popover.sourceRect = CGRectMake(CGRectGetMidX(root.view.bounds), CGRectGetMidY(root.view.bounds), 0, 0);
        popover.permittedArrowDirections = 0;
        controller = sheet;
    } else {
        if (![QLPreviewController canPreviewItem:self.file]) {
            [self finish:NO];
            return;
        }
        QLPreviewController *preview = [QLPreviewController new];
        preview.dataSource = self;
        preview.delegate = self;
        controller = preview;
    }
    self.controller = controller;
    self.presenting = YES;
    [root presentViewController:controller animated:YES completion:^{
        self.presenting = NO;
        if (self.cancelled && activeDocument == self) [self cancel];
    }];
    if (!controller.presentingViewController) [self finish:NO];
    else if (!chooser) controller.presentationController.delegate = self;
}
@end

void dsh_document_show(uintptr_t ticket, const char *path, bool chooser) {
    @autoreleasepool {
        NSURL *file = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        if (![NSFileManager.defaultManager setAttributes:@{NSFileProtectionKey: NSFileProtectionComplete}
                                          ofItemAtPath:file.path error:nil]) {
            dsh_document_complete(ticket, false);
            return;
        }
        dispatch_async(dispatch_get_main_queue(), ^{
            UIViewController *root = UIApplication.sharedApplication.delegate.window.rootViewController;
            if (!root.viewIfLoaded.window || root.presentedViewController ||
                root.view.window.windowScene.activationState != UISceneActivationStateForegroundActive ||
                !dsh_document_live(ticket)) {
                dsh_document_complete(ticket, false);
                return;
            }
            DSHDocument *request = [DSHDocument new];
            request.file = file;
            request.ticket = ticket;
            activeDocument = request;
            [request showFrom:root chooser:chooser];
        });
    }
}

void dsh_document_cancel(uintptr_t ticket) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (activeDocument.ticket == ticket) [activeDocument cancel];
    });
}
