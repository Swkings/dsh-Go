//go:build ios && cgo

#import <UIKit/UIKit.h>
#include <string.h>

extern void dsh_shortcut_open(const char *);

BOOL dsh_handle_shortcut(UIApplicationShortcutItem *item) {
    NSString *prefix = [NSBundle.mainBundle.bundleIdentifier stringByAppendingString:@"."];
    if (![item.type hasPrefix:prefix]) return NO;
    NSString *action = [item.type substringFromIndex:prefix.length];
    if (![action isEqualToString:@"new"] && ![action isEqualToString:@"voice"] &&
        ![action hasPrefix:@"chat."]) return NO;
    // The Go runtime may still be starting. Preserve the order of consecutive taps.
    static dispatch_queue_t queue;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        queue = dispatch_queue_create("dsh.shortcuts", DISPATCH_QUEUE_SERIAL);
    });
    dispatch_async(queue, ^{
        dsh_shortcut_open(action.UTF8String);
    });
    return YES;
}

void dsh_publish_shortcuts(const char *json) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:json length:strlen(json)];
        NSArray *recent = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        dispatch_async(dispatch_get_main_queue(), ^{
            NSMutableArray *items = [NSMutableArray array];
            NSString *prefix = [NSBundle.mainBundle.bundleIdentifier stringByAppendingString:@".chat."];
            for (NSDictionary *row in recent) {
                [items addObject:[[UIApplicationShortcutItem alloc]
                    initWithType:[prefix stringByAppendingString:row[@"id"]]
                    localizedTitle:row[@"title"] localizedSubtitle:nil
                    icon:[UIApplicationShortcutIcon iconWithSystemImageName:@"bubble.left"] userInfo:nil]];
            }
            UIApplication.sharedApplication.shortcutItems = items;
        });
    }
}
