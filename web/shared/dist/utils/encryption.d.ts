/**
 * AES-256-GCM encryption for storing third-party API keys at rest.
 * Uses the platform ENCRYPTION_KEY (32+ chars) as the key material.
 */
/**
 * Encrypt a plaintext string -> base64-encoded ciphertext (iv:tag:encrypted).
 */
export declare function encryptSecret(plaintext: string, encryptionKey: string): string;
/**
 * Decrypt a ciphertext string (iv:tag:encrypted) -> plaintext.
 */
export declare function decryptSecret(ciphertext: string, encryptionKey: string): string;
/**
 * Mask an API key for display: show first 4 and last 4 chars.
 */
export declare function maskApiKey(key: string): string;
