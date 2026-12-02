export declare const UK_DL_NUMBER_RE: RegExp;
export interface UkDlDecoded {
    dateOfBirth: string | null;
    sex: 'M' | 'F' | null;
}
export declare function decodeUkDlNumber(raw: string | null | undefined): UkDlDecoded | null;
/** Return the canonical 16-char DVLA number (issue number stripped), or null. */
export declare function normalizeUkDlNumber(raw: string | null | undefined): string | null;
/**
 * Find a valid UK DL number anywhere in OCR text — used to recover the licence
 * number when the numbered-field parser mis-attributes field 5 (e.g. the number
 * sits on a separate line from its "5." label, or is merged with field 7).
 * Each candidate token is validated by the decoder, so a random match cannot win.
 */
export declare function findUkDlNumber(rawText: string | null | undefined): string | null;
/**
 * Deterministic UK driving-licence detector for OCR text. UK DLs have no MRZ, so
 * the issuing country cannot be inferred from a checksum the way passports/ID cards
 * are — when the caller supplies no country, this lets the engine still route to the
 * UK extractor. Triggers on a decoder-validated DVLA licence number, or the UK-only
 * "DVLA" marker — both strong signals that will not false-positive on other cards.
 */
export declare function isLikelyUkDl(rawText: string | null | undefined): boolean;
/**
 * Extract all DD.MM.YYYY (or /- separated) dates from OCR text as ISO strings,
 * interpreted day-month-year (UK convention). Invalid day/month combinations are
 * dropped. Used to recover the expiry when its "4b." label is garbled by OCR.
 */
export declare function findDatesInText(rawText: string | null | undefined): string[];
export interface UkDlCrossCheckTarget {
    document_number?: string | null;
    date_of_birth?: string | null;
    expiration_date?: string | null;
    confidence_scores?: Record<string, number> | null;
    raw_text?: string | null;
}
/**
 * For a GB driving licence, using the raw OCR text and the checksum-grade licence
 * number to make extraction robust to OCR quirks. All deterministic; never a gate:
 *   - normalise the licence number to its canonical 16-char form, recovering it
 *     from the text when field 5 was mis-parsed;
 *   - fill/confirm the DOB from the DOB encoded in the licence number;
 *   - recover a missing expiry (4b) when OCR garbles its label — the latest date
 *     on the card that is not the DOB (the issue date is always earlier).
 */
export declare function applyUkDlCrossCheck(target: UkDlCrossCheckTarget, country?: string | null): void;
