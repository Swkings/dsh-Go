//go:build ios && cgo

#import <Foundation/Foundation.h>

int dsh_vault_no_backup(const char *path) {
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
        if (![url setResourceValue:@YES forKey:NSURLIsExcludedFromBackupKey error:NULL]) return 0;
        id excluded = nil;
        return [url getResourceValue:&excluded forKey:NSURLIsExcludedFromBackupKey error:NULL] && [excluded boolValue];
    }
}
