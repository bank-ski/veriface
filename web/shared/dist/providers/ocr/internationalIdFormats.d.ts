/**
 * International ID Format Registry
 *
 * Country-specific document number patterns, localized field labels,
 * and date format hints for OCR extraction.
 */
export interface CountryDocFormat {
    type: 'drivers_license' | 'national_id' | 'passport';
    id_number_regex: RegExp;
    field_labels: {
        name: RegExp[];
        date_of_birth: RegExp[];
        expiry_date: RegExp[];
        id_number: RegExp[];
        nationality: RegExp[];
        address: RegExp[];
        issuing_authority: RegExp[];
    };
    date_format: 'DMY' | 'MDY' | 'YMD';
    has_mrz: boolean;
}
export interface CountryIdFormat {
    country: string;
    document_types: CountryDocFormat[];
}
/**
 * Generic EU document layouts.
 *
 * Used as a fallback when a country is not present in the registry below. Driving
 * licences and ID cards across the EU follow harmonised layouts — numbered fields
 * per Directive 2006/126/EC for licences, ICAO MRZ for ID cards and passports — so
 * a country-specific entry is not required to extract them correctly.
 *
 * Without this fallback, any unregistered country falls through to the US-centric
 * extraction path, which cannot read either layout.
 */
export declare const GENERIC_EU_FORMATS: Record<string, CountryDocFormat>;
/**
 * Return a generic EU layout for a document type, or null if unsupported.
 * Callers should use this only when getCountryFormat() yields no country entry.
 */
export declare function getGenericEUFormat(documentType: string): CountryDocFormat | null;
export declare const INTERNATIONAL_ID_FORMATS: Record<string, CountryIdFormat>;
/**
 * Get the format definition for a country + document type.
 * Returns null if the country or document type is not in the registry.
 */
export declare function getCountryFormat(country: string, documentType: string): CountryDocFormat | null;
/**
 * Validate a document number against the country-specific format.
 */
export declare function validateIdNumber(country: string, documentType: string, idNumber: string): boolean;
/**
 * International document header noise phrases to filter out during OCR.
 */
export declare const INTERNATIONAL_HEADER_NOISE: Set<string>;
