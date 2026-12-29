//go:build ios && cgo

#import <UIKit/UIKit.h>
#include <stdbool.h>
#include <stdint.h>

extern void dsh_replay_update(char *ticket, bool withdrawn);
extern void dsh_share_activate(char *path);
extern void dsh_replay_read(uintptr_t request, char *path);

@interface DSHReplaySource : NSObject
@property(nonatomic, weak) UIScene *scene;
@property(nonatomic, copy) NSString *ticket;
@property(nonatomic, strong) NSURL *url;
@property(nonatomic) BOOL scoped;
@property(nonatomic) BOOL inboxCandidate;
@end

@implementation DSHReplaySource
- (void)dealloc {
    if (_scoped) [_url stopAccessingSecurityScopedResource];
}
@end

// UIKit delivers on main. Keep the same ordering if cold launch precedes
// the Go service, without waiting for the runtime or holding a lock on main.
static dispatch_queue_t inboxQueue(void) {
    static dispatch_queue_t queue;
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        queue = dispatch_queue_create("dsh.replay.inbox", DISPATCH_QUEUE_SERIAL);
    });
    return queue;
}

static void notifyReplay(NSString *ticket, bool withdrawn) {
    dispatch_async(inboxQueue(), ^{
        dsh_replay_update((char *)ticket.UTF8String, withdrawn);
    });
}

static DSHReplaySource *pendingReplay;

void dsh_share_scene(BOOL active) {
    dispatch_async(inboxQueue(), ^{
        if (!active) {
            dsh_share_activate("");
            return;
        }
        @synchronized (DSHReplaySource.class) {
            if (pendingReplay) return;
        }
        NSString *group = [NSBundle.mainBundle objectForInfoDictionaryKey:@"DSHShareGroup"];
        if (!group.length) return;
        NSURL *root = [NSFileManager.defaultManager containerURLForSecurityApplicationGroupIdentifier:group];
        NSURL *inbox = [root URLByAppendingPathComponent:@"share-inbox" isDirectory:YES];
        if (inbox) dsh_share_activate((char *)inbox.fileSystemRepresentation);
    });
}

void dsh_replay_open(UIScene *scene, NSSet<UIOpenURLContext *> *contexts) {
    if (contexts.count != 1) return;
    UIOpenURLContext *context = contexts.anyObject;
    NSURL *url = context.URL;
    if (!url.isFileURL || (url.host.length && ![url.host.lowercaseString isEqualToString:@"localhost"]) ||
        ![url.pathExtension.lowercaseString isEqualToString:@"dshgo"]) return;
    DSHReplaySource *source = [DSHReplaySource new];
    source.scene = scene;
    source.ticket = NSUUID.UUID.UUIDString;
    source.url = url;
    source.scoped = [url startAccessingSecurityScopedResource];
    source.inboxCandidate = !context.options.openInPlace;
    @synchronized (DSHReplaySource.class) {
        pendingReplay = source;
    }
    notifyReplay(source.ticket, false);
}

void dsh_replay_disconnect(UIScene *scene) {
    NSString *ticket;
    @synchronized (DSHReplaySource.class) {
        if (pendingReplay.scene != scene) return;
        ticket = pendingReplay.ticket;
        pendingReplay = nil;
    }
    notifyReplay(ticket, true);
}

// Only UIKit's private Inbox copy can be read without a security scope.
// Never accept arbitrary file URLs into the application's own storage.
static BOOL inboxCopy(NSURL *url) {
    NSFileManager *files = NSFileManager.defaultManager;
    NSURL *documents = [files URLsForDirectory:NSDocumentDirectory inDomains:NSUserDomainMask].firstObject;
    NSURL *folder = url.URLByDeletingLastPathComponent.URLByResolvingSymlinksInPath;
    NSString *inbox = [NSBundle.mainBundle.bundleIdentifier stringByAppendingString:@"-Inbox"];
    return [folder.path isEqualToString:[documents.URLByResolvingSymlinksInPath URLByAppendingPathComponent:@"Inbox"].path] ||
           [folder.path isEqualToString:[files.temporaryDirectory.URLByResolvingSymlinksInPath URLByAppendingPathComponent:inbox].path];
}

int dsh_replay_resolve(const char *ticket, uintptr_t request) {
    @autoreleasepool {
        DSHReplaySource *source;
        @synchronized (DSHReplaySource.class) {
            source = pendingReplay;
            if (![source.ticket isEqualToString:[NSString stringWithUTF8String:ticket]]) return 0;
            if (!request) {
                pendingReplay = nil;
                return 1;
            }
        }
        // The retained source keeps its scope until the coordinator is done,
        // even if another document arrives while the provider is reading.
        NSError *error = nil;
        if (source.scoped || (source.inboxCandidate && inboxCopy(source.url))) {
            NSFileCoordinator *coordinator = [[NSFileCoordinator alloc] initWithFilePresenter:nil];
            [coordinator coordinateReadingItemAtURL:source.url options:NSFileCoordinatorReadingWithoutChanges
                                              error:&error byAccessor:^(NSURL *local) {
                @synchronized (DSHReplaySource.class) {
                    if (source != pendingReplay) return;
                }
                if (local.isFileURL && (source.scoped || inboxCopy(local))) {
                    dsh_replay_read(request, (char *)local.fileSystemRepresentation);
                }
            }];
        }
        @synchronized (DSHReplaySource.class) {
            if (source != pendingReplay) return 0;
            pendingReplay = nil;
        }
        return error ? -1 : 1;
    }
}
