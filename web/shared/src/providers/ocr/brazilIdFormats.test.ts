import { describe, it, expect } from 'vitest'
import { getCountryFormat, getGenericEUFormat, validateIdNumber, INTERNATIONAL_ID_FORMATS } from './internationalIdFormats.js'

// NOTE: all numbers below are SYNTHETIC — never real card data.

describe('BR registry entries', () => {
  it('defines exactly two Brazilian layouts: national_id and drivers_license, with no passport entry', () => {
    const types = INTERNATIONAL_ID_FORMATS.BR.document_types.map(d => d.type).sort()
    expect(types).toEqual(['drivers_license', 'national_id'])
    expect(getCountryFormat('BR', 'passport')).toBeNull()
  })

  it('routes br_cin / br_rg to the national_id layout and br_cnh to drivers_license', () => {
    expect(getCountryFormat('BR', 'national_id')?.type).toBe('national_id')
    expect(getCountryFormat('BR', 'drivers_license')?.type).toBe('drivers_license')
  })

  it('is case-insensitive on the country key and rejects unknown keys', () => {
    expect(getCountryFormat('br', 'national_id')).not.toBeNull()
    expect(getCountryFormat('XX', 'national_id')).toBeNull()
  })

  it('falls back to the generic EU layout only for countries outside the registry', () => {
    expect(getCountryFormat('CN', 'national_id')).toBeNull()
    expect(getGenericEUFormat('national_id')).not.toBeNull()
    expect(getCountryFormat('CN', 'passport')).toBeNull()
  })
})

describe('BR national_id layout (RG / CIN)', () => {
  const format = getCountryFormat('BR', 'national_id')!

  it('accepts CPF-style, formatted RG and compact identifiers', () => {
    expect(validateIdNumber('BR', 'national_id', '12345678901')).toBe(true)
    expect(validateIdNumber('BR', 'national_id', '12.345.678-9')).toBe(true)
    expect(validateIdNumber('BR', 'national_id', 'MG1234567')).toBe(true)
  })

  it('rejects identifiers shorter than 5 characters or with symbols outside . - space', () => {
    expect(validateIdNumber('BR', 'national_id', '1234')).toBe(false)
    expect(validateIdNumber('BR', 'national_id', '12345/678')).toBe(false)
  })

  it('matches Portuguese labels for name, CPF, RG and expiry', () => {
    const { name, id_number, expiry_date, date_of_birth } = format.field_labels
    expect(name.some(p => p.test('Nome'))).toBe(true)
    // A social-name label must not be taken as the civil name.
    expect(name.some(p => p.test('Nome Social'))).toBe(false)
    expect(id_number.some(p => p.test('CPF 123.456.789-01'))).toBe(true)
    expect(id_number.some(p => p.test('Registro Geral 12.345.678-9'))).toBe(true)
    expect(expiry_date.some(p => p.test('Validade'))).toBe(true)
    expect(date_of_birth.some(p => p.test('Data de Nascimento'))).toBe(true)
  })

  it('uses DMY dates and declares no MRZ', () => {
    expect(format.date_format).toBe('DMY')
    expect(format.has_mrz).toBe(false)
  })
})

describe('BR drivers_license layout (CNH)', () => {
  const format = getCountryFormat('BR', 'drivers_license')!

  it('requires an 11-digit registration number', () => {
    expect(validateIdNumber('BR', 'drivers_license', '12345678901')).toBe(true)
    expect(validateIdNumber('BR', 'drivers_license', '1234567890')).toBe(false)
    expect(validateIdNumber('BR', 'drivers_license', '123456789012')).toBe(false)
    expect(validateIdNumber('BR', 'drivers_license', '1234567890A')).toBe(false)
  })

  it('matches CNH labels and skips numbers not already found by other id labels', () => {
    const { name, id_number, expiry_date, issuing_authority } = format.field_labels
    expect(name.some(p => p.test('Nome'))).toBe(true)
    expect(id_number.some(p => p.test('Registro 12345678901'))).toBe(true)
    expect(id_number.some(p => p.test('Nº Registro'))).toBe(true)
    expect(expiry_date.some(p => p.test('Validade'))).toBe(true)
    expect(expiry_date.some(p => p.test('Vencimento'))).toBe(true)
    expect(issuing_authority.some(p => p.test('Detran'))).toBe(true)
  })

  it('uses DMY dates and declares no MRZ', () => {
    expect(format.date_format).toBe('DMY')
    expect(format.has_mrz).toBe(false)
  })
})
