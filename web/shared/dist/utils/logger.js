const consoleLogger = {
    info: (msg, meta) => console.log(`[INFO] ${msg}`, meta ?? ''),
    warn: (msg, meta) => console.warn(`[WARN] ${msg}`, meta ?? ''),
    error: (msg, meta) => console.error(`[ERROR] ${msg}`, meta ?? ''),
    debug: (msg, meta) => console.debug(`[DEBUG] ${msg}`, meta ?? ''),
};
let _logger = consoleLogger;
export function configureSharedLogger(l) {
    _logger = l;
}
export const logger = new Proxy({}, {
    get: (_target, prop) => (...args) => _logger[prop](...args),
});
