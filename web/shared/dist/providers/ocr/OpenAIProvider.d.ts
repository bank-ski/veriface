import { OCRProvider } from '../types.js';
import { OCRData } from '../../types/index.js';
export declare class OpenAIProvider implements OCRProvider {
    readonly name = "openai";
    processDocument(buffer: Buffer, documentType: string, _issuingCountry?: string): Promise<OCRData>;
    private buildPrompt;
    private parseResponse;
    private detectMimeType;
}
