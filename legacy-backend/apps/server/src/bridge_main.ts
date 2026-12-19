/**
 * Temporary Node bridge used while advanced backend features are still being
 * migrated to the Go backend.
 *
 * It boots the original Trilium core on the SAME SQLite database as the Go
 * server and exposes the original Express routes on a private loopback port.
 * The Go server authenticates/authorizes requests and proxies only the routes
 * it has not implemented yet to this process.
 */

import { initializeCore, options, type ClientMessageHandler, type MessagingProvider, type WebSocketMessage } from "@triliumnext/core";
import fs from "fs";
import path from "path";

const legacyPort = Number(process.env.TRILIUM_LEGACY_PORT || 18089);
const legacyHost = process.env.TRILIUM_LEGACY_HOST || "127.0.0.1";
const goInternalUrl = (process.env.TRILIUM_GO_INTERNAL_URL || "http://127.0.0.1:8080").replace(/\/$/, "");
const internalToken = process.env.TRILIUM_LEGACY_INTERNAL_TOKEN || "";

class GoBridgeMessagingProvider implements MessagingProvider {
    private handler?: ClientMessageHandler;

    sendMessageToAllClients(message: WebSocketMessage): void {
        // Forward every broadcast from the legacy backend to the Go WebSocket hub.
        void fetch(`${goInternalUrl}/internal/legacy/broadcast`, {
            method: "POST",
            headers: {
                "content-type": "application/json",
                "x-trilium-go-internal": internalToken
            },
            body: JSON.stringify(message)
        }).catch((e) => {
            console.error("Failed to forward legacy WebSocket message to Go:", e?.message || e);
        });
    }

    sendMessageToClient(_clientId: string, _message: WebSocketMessage): boolean {
        return false;
    }

    setClientMessageHandler(handler: ClientMessageHandler): void {
        this.handler = handler;
    }

    getClientCount(): number {
        return 0;
    }

    dispose(): void {
        this.handler = undefined;
    }
}

async function main() {
    // Ensure the copied server assets are used instead of trying to launch Vite.
    process.env.NODE_ENV ??= "production";
    process.env.TRILIUM_ENV ??= "production";
    if (!process.env.TRILIUM_RESOURCE_DIR) {
        process.env.TRILIUM_RESOURCE_DIR = path.resolve(import.meta.dirname);
    }

    const [{ default: config }, { default: dataDirs }, { default: BetterSqlite3Provider },
        { default: ServerBackupService }, { default: AsyncLocalStorageExecutionContext },
        { loadCoreSchema }, { default: NodejsCryptoProvider }, { default: NodejsInAppHelpProvider },
        { default: ServerLogService }, { default: ServerPlatformProvider },
        { createServerKeyring }, { default: NodeRequestProvider }, { RESOURCE_DIR },
        { consumeSetupMarker, setupPlatform }, { default: NodejsZipProvider }] = await Promise.all([
        import("./services/config.js"),
        import("./services/data_dir.js"),
        import("./sql_provider.js"),
        import("./backup_provider.js"),
        import("./cls_provider.js"),
        import("./core_assets.js"),
        import("./crypto_provider.js"),
        import("./in_app_help_provider.js"),
        import("./log_provider.js"),
        import("./platform_provider.js"),
        import("./services/keyring/index.js"),
        import("./services/request.js"),
        import("./services/resource_dir.js"),
        import("./services/setup_marker.js"),
        import("./zip_provider.js")
    ]);
    const { serverZipExportProviderFactory } = await import("./services/export/zip/factory.js");

    (await import("./services/database_restore.js")).recoverInterruptedRestore();

    const dbProvider = new BetterSqlite3Provider();
    dbProvider.loadFromFile(dataDirs.DOCUMENT_PATH, config.General.readOnly);

    const logService = new ServerLogService();
    const messaging = new GoBridgeMessagingProvider();

    await initializeCore({
        dbConfig: {
            provider: dbProvider,
            isReadOnly: config.General.readOnly,
            onTransactionCommit() {
                void import("@triliumnext/core").then(({ ws }) => {
                    ws.sendTransactionEntityChangesToAllClients();
                });
            },
            onTransactionRollback() {
                void import("@triliumnext/core").then(({ becca_loader }) => {
                    becca_loader.recoverFromRollback();
                });
            }
        },
        crypto: new NodejsCryptoProvider(),
        zip: new NodejsZipProvider(),
        zipExportProviderFactory: serverZipExportProviderFactory,
        request: new NodeRequestProvider(),
        executionContext: new AsyncLocalStorageExecutionContext(),
        messaging,
        schema: loadCoreSchema(),
        platform: new ServerPlatformProvider(),
        log: logService,
        translations: (await import("./services/i18n.js")).initializeTranslationsWithParams,
        getDemoArchive: async () => fs.readFileSync(path.join(RESOURCE_DIR, "db", "demo.zip")),
        inAppHelp: new NodejsInAppHelpProvider(),
        backup: new ServerBackupService(options),
        image: (await import("./services/image_provider.js")).serverImageProvider,
        config,
        keyring: createServerKeyring("server"),
        setupMarker: consumeSetupMarker(),
        setupPlatform,
        extraAppInfo: {
            nodeVersion: process.version,
            dataDirectory: path.resolve(dataDirs.TRILIUM_DATA_DIR)
        }
    });

    // Register the Node-only extension points normally wired in www.ts.
    (await import("./services/notifications/email/index.js")).registerEmailChannelType();
    (await import("./services/notifications/notification_secrets.js")).registerWebhookChannelType();
    const buildApp = (await import("./app.js")).default;
    const app = await buildApp();
    (await import("./services/handlers.js")).registerOcrHandlers();
    (await import("./services/llm/index.js")).registerServerLlmExtensions();
    (await import("./services/toc/pdf.js")).registerPdfTocGenerator();
    const { ws } = await import("@triliumnext/core");
    ws.init();

    const server = app.listen(legacyPort, legacyHost, () => {
        console.log(`[legacy-backend] listening on http://${legacyHost}:${legacyPort}`);
    });
    server.on("error", (err) => {
        console.error("[legacy-backend] server error:", err);
        process.exit(1);
    });
    const shutdown = () => {
        server.close(() => process.exit(0));
        setTimeout(() => process.exit(0), 1500).unref();
    };
    process.on("SIGINT", shutdown);
    process.on("SIGTERM", shutdown);
}

main().catch((err) => {
    console.error("[legacy-backend] fatal startup error:", err);
    process.exit(1);
});
