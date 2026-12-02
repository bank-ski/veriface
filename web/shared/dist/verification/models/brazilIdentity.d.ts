/** Local text validation only. CPF checksums do not query Receita Federal or
 * establish issuance/authenticity. RG numbering varies by state; no invented
 * nationwide RG checksum is applied. */
export type BrazilIdentityType = 'br_cin' | 'br_rg';
export declare class BrazilIdentityError extends Error {
    readonly reason: 'invalid' | 'expired' | 'mismatch';
    constructor(reason: 'invalid' | 'expired' | 'mismatch');
}
export declare function validCPF(value: string): boolean;
export declare function extractBrazilDriverLicenseSide(raw: string): {
    date_of_birth: string | undefined;
    issue_date: string | undefined;
    expiry_date: string | undefined;
    full_name: string | undefined;
    cpf: string | undefined;
    document_number: string | undefined;
};
/** CNH is a separate document type with its own printed registration number. */
export declare function validateBrazilDriverLicense(front: string, back: string, today?: string): {
    document_type: "br_cnh";
    issuing_country: "BR";
    date_of_birth: string | undefined;
    issue_date: string | undefined;
    expiry_date: string | undefined;
    full_name: string | undefined;
    cpf: string | undefined;
    document_number: string | undefined;
};
export declare function repairOcrNameDigits(value: string): string;
export declare function extractBrazilIdentitySide(raw: string, kind?: BrazilIdentityType): {
    full_name: string | undefined;
    cpf: string | undefined;
    rg: string | undefined;
    date_of_birth: string | undefined;
    issue_date: string | undefined;
    expiry_date: string | undefined;
    issuing_state: string | undefined;
    issuing_authority: string | undefined;
    issuing_authority_explicit: boolean;
    indefinite: boolean;
};
export declare function findBrazilIdentityTitle(text: string): string | undefined;
export declare function conflictsWithBrazilDocumentType(raw: string, kind: BrazilIdentityType | 'br_cnh'): boolean;
/** Add explicitly labelled values read from the same reverse image without
 * replacing fields already extracted from the full image. */
export declare function mergeBrazilRgBackOcr(fullText: string, croppedText: string): string;
export declare function validateBrazilIdentity(front: string, back: string, kind: BrazilIdentityType, today?: string): {
    document_type: BrazilIdentityType;
    issuing_country: string;
    document_number: string;
    full_name: string | undefined;
    cpf: string | undefined;
    rg: string | undefined;
    date_of_birth: string | undefined;
    issue_date: string | undefined;
    expiry_date: string | undefined;
    issuing_state: string | undefined;
    issuing_authority: string | undefined;
    issuing_authority_explicit: boolean;
    indefinite: boolean;
};
