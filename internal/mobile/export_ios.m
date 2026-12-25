//go:build ios && cgo

#import <UIKit/UIKit.h>
#import <objc/runtime.h>
#include <string.h>

extern void dsh_save_complete(int status);

@interface DSHExport : NSObject <UIDocumentPickerDelegate, UIAdaptivePresentationControllerDelegate>
@property(nonatomic) BOOL finished;
@end

@implementation DSHExport
- (void)finish:(int)status {
    if (self.finished) return;
    self.finished = YES;
    dsh_save_complete(status);
}

- (void)documentPicker:(UIDocumentPickerViewController *)picker didPickDocumentsAtURLs:(NSArray<NSURL *> *)urls {
    [self finish:urls.count ? 1 : -1];
}

- (void)documentPickerWasCancelled:(UIDocumentPickerViewController *)picker {
    [self finish:0];
}

- (void)presentationControllerDidDismiss:(UIPresentationController *)controller {
    [self finish:0];
}
@end

char *dsh_export_cache(void) {
    @autoreleasepool {
        return strdup(NSTemporaryDirectory().fileSystemRepresentation);
    }
}

int dsh_save_document(const char *path) {
    @autoreleasepool {
        NSURL *file = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        if (![NSFileManager.defaultManager setAttributes:@{NSFileProtectionKey: NSFileProtectionComplete}
                                          ofItemAtPath:file.path error:nil]) return 0;
        dispatch_async(dispatch_get_main_queue(), ^{
            DSHExport *request = [DSHExport new];
            UIViewController *root = UIApplication.sharedApplication.delegate.window.rootViewController;
            if (!root.viewIfLoaded.window || root.presentedViewController) {
                [request finish:-2];
                return;
            }
            UIDocumentPickerViewController *picker =
                [[UIDocumentPickerViewController alloc] initForExportingURLs:@[file] asCopy:YES];
            picker.delegate = request;
            objc_setAssociatedObject(picker, @selector(finish:), request, OBJC_ASSOCIATION_RETAIN_NONATOMIC);
            [root presentViewController:picker animated:YES completion:nil];
            picker.presentationController.delegate = request;
        });
        return 1;
    }
}
