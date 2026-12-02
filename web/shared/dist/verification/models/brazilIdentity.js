export class BrazilIdentityError extends Error {
    reason;
    constructor(reason) {
        super(reason);
        this.reason = reason;
    }
}
const normalized = (text) => text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toUpperCase().replace(/\r/g, '');
const STATES = {
    ACRE: 'AC', ALAGOAS: 'AL', AMAPA: 'AP', AMAZONAS: 'AM', BAHIA: 'BA', CEARA: 'CE', 'DISTRITO FEDERAL': 'DF',
    'ESPIRITO SANTO': 'ES', GOIAS: 'GO', MARANHAO: 'MA', 'MATO GROSSO DO SUL': 'MS', 'MATO GROSSO': 'MT',
    'MINAS GERAIS': 'MG', PARA: 'PA', PARAIBA: 'PB', PARANA: 'PR', PERNAMBUCO: 'PE', PIAUI: 'PI',
    'RIO DE JANEIRO': 'RJ', 'RIO GRANDE DO NORTE': 'RN', 'RIO GRANDE DO SUL': 'RS', RONDONIA: 'RO',
    RORAIMA: 'RR', 'SANTA CATARINA': 'SC', 'SAO PAULO': 'SP', SERGIPE: 'SE', TOCANTINS: 'TO',
};
const nextLabel = /^(?:NOME|FILIACAO|CPF|REGISTRO|DATA|NASCIMENTO|NATURALIDADE|VALIDADE|SEXO|NACIONALIDADE|ORGAO|ASSINATURA|DOC\.?\s*ORIGEM)\b/;
function candidates(text, label) {
    const lines = normalized(text).replace(/REGISTRO\s*\n\s*GERAL/g, 'REGISTRO GERAL').split('\n').map(s => s.trim()).filter(Boolean);
    const result = [];
    for (let i = 0; i < lines.length; i++) {
        const match = label.exec(lines[i]);
        if (!match)
            continue;
        const rest = lines[i].slice(match.index + match[0].length).replace(/^\s*(?:\/\s*(?:DATE OF BIRTH|DATE OF ISSUE|EXPIRY DATE|PERSONAL NUMBER|NAME))?\s*[:.\-]?\s*/, '');
        if (rest)
            result.push(rest);
        for (let offset = 1; offset <= 2 && i + offset < lines.length; offset++) {
            const value = lines[i + offset];
            if (nextLabel.test(value))
                break;
            if (/^(?:NAME|DATE OF BIRTH|DATE OF ISSUE|PERSONAL NUMBER|GERAL)$/.test(value))
                continue;
            result.push(value);
            break;
        }
    }
    return result;
}
function unique(values) {
    const distinct = [...new Set(values.filter((v) => !!v))];
    if (distinct.length > 1)
        throw new BrazilIdentityError('mismatch');
    return distinct[0];
}
// 卡面 CPF 的印刷形状：529.982.247-25、529.982.247/25、529982247/25 与裸 11 位；
// 斜杠变体常见于旧版 SP 证件，最终以 validCPF 校验位为准。
const CPF_NUMBER_SHAPE = /\b(?:\d{3}\s*\.\s*\d{3}\s*\.\s*\d{3}\s*[-/]\s*\d{2}|\d{9}\s*\/\s*\d{2}|\d{11})\b/;
export function validCPF(value) {
    const cpf = value.replace(/[.\-\s]/g, '');
    if (!/^\d{11}$/.test(cpf) || /^(\d)\1{10}$/.test(cpf))
        return false;
    for (let length = 9; length <= 10; length++) {
        const sum = [...cpf.slice(0, length)].reduce((s, d, i) => s + Number(d) * (length + 1 - i), 0);
        const remainder = (sum * 10) % 11;
        if ((remainder === 10 ? 0 : remainder) !== Number(cpf[length]))
            return false;
    }
    return true;
}
function date(value) {
    const match = value.match(/\b(\d{1,2})[/.\-\s]+(\d{1,2}|JAN|FEV|MAR|ABR|MAI|JUN|JUL|AGO|SET|OUT|NOV|DEZ)[/.\-\s]+(\d{4})\b/);
    if (!match)
        return null;
    const months = ['JAN', 'FEV', 'MAR', 'ABR', 'MAI', 'JUN', 'JUL', 'AGO', 'SET', 'OUT', 'NOV', 'DEZ'];
    const month = /^\d+$/.test(match[2]) ? Number(match[2]) : months.indexOf(match[2]) + 1;
    const iso = `${match[3]}-${String(month).padStart(2, '0')}-${match[1].padStart(2, '0')}`;
    const parsed = new Date(`${iso}T00:00:00Z`);
    return Number.isFinite(parsed.getTime()) && parsed.toISOString().slice(0, 10) === iso ? iso : null;
}
const cnhTitle = /CARTEIRA\s+NACIONAL\s+DE\s+HABILITACAO/;
const cnhRegistrationLabel = '(?:N(?:UMERO|[º°O.]|\\^?\\{)[ \\t]*(?:DE[ \\t]*)?)?REGISTRO';
const cnhCpfPattern = '(?:\\d{3}[ \\t]*\\.[ \\t]*\\d{3}[ \\t]*\\.[ \\t]*\\d{3}[ \\t]*-[ \\t]*\\d{2}|\\d{11})';
const cnhPairedIdRows = new RegExp(`^[ \\t.-]*(?:4D[.:-]?[ \\t]*)?CPF[ \\t]+5[.:-]?[ \\t]*${cnhRegistrationLabel}(?:[ \\t-]+(?:9[.:-]?[ \\t]*)?CAT[. -]*HAB\\.?)?[ \\t]*\\n[ \\t]*(${cnhCpfPattern})[ \\t]+(\\d{11})(?:[ \\t]+[A-Z]{1,3})?[ \\t]*$`, 'gm');
const cnhLabels = (raw) => normalized(raw)
    // When two labels and their values are emitted as two merged lines,
    // restore the documented column order only if both value shapes are present.
    .replace(cnhPairedIdRows, 'CPF $1\nREGISTRO $2')
    .replace(/^[ \t.-]*(?:4[A48]?[.:-]?[ \t]*)?DATA[ \t]*(?:D[AE][ \t]+)?EMISSAO[ \t]*4B[.:-]?[ \t]*VALIDADE\b/gm, 'DATA EMISSAO\nVALIDADE')
    .replace(/([^ \t\n])[ \t]+(?=(?:4[ABD][.:-]?[ \t]*(?:DATA|VALIDADE|CPF)|5[.:-]?[ \t]+N(?:UMERO|[º°O.]|\^?\{)))/g, '$1\n')
    .replace(/^[ \t.-]*(?:2[ \t]*(?:E[ \t]*)?1|[1-6][A-D]?)[ \t]*[.\-:]?[ \t]+(?=[A-Z])/gm, '');
function extractCnhIdentifiers(text) {
    const full_name = unique(candidates(text, /^NOME(?:\s+E\s+SOBRENOME)?\b(?!\s+SOCIAL)/).map(value => {
        const name = value.replace(/[ \t]+\d{1,2}[/.-]\d{1,2}[/.-]\d{4}\b.*$/, '').trim();
        if (/\b(?:SOBRENOME|HABILITACAO)\b/.test(name))
            return null;
        return /^[A-Z][A-Z '\-]{3,119}$/.test(name) && name.split(/\s+/).length >= 2 && !nextLabel.test(name) ? name : null;
    }));
    const cpfValue = new RegExp(`^${cnhCpfPattern}(?!\\d)`);
    const cpf = unique(candidates(text, /^CPF\b/).map(value => value.match(cpfValue)?.[0].replace(/\D/g, '') ?? null));
    const document_number = unique(candidates(text, new RegExp(`^${cnhRegistrationLabel}\\b`))
        .map(value => value.match(/^\d{11}(?!\d)/)?.[0] ?? null));
    return { full_name, cpf, document_number };
}
function extractCnhDates(text) {
    const date_of_birth = unique(candidates(text, /^(?:DATA[^\n]*?\s)?NASCIMENTO\b/).map(date));
    const issueLabel = /^(?:DATA\s+(?:D[AE]\s+)?)?(?:EMISSAO|EXPEDICAO)\b/;
    const expiryLabel = /^(?:DATA\s+(?:D[AE]\s+)?)?(?:VALIDADE|VENCIMENTO)\b/;
    // OCR may fuse the adjacent numbered issue/expiry labels into one row.
    const pairedDates = text.match(/^[ \t]*(?:DATA[ \t]+(?:D[AE][ \t]+)?)?(?:EMISSAO|EXPEDICAO)[ \t]*(?:\n[ \t]*)?(?:4B[.\-:]?[ \t]*)?VALIDADE(?:[ \t]+ACC)?[ \t]*\n([^\n]+)/m);
    if (pairedDates) {
        const values = pairedDates[1].match(/\b\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4}\b/g);
        if (values?.length === 2) {
            return { date_of_birth, issue_date: date(values[0]) ?? undefined, expiry_date: date(values[1]) ?? undefined };
        }
    }
    return {
        date_of_birth,
        issue_date: unique(candidates(text, issueLabel).map(date)),
        expiry_date: unique(candidates(text, expiryLabel).map(date)),
    };
}
export function extractBrazilDriverLicenseSide(raw) {
    const text = cnhLabels(raw);
    return { ...extractCnhIdentifiers(text), ...extractCnhDates(text) };
}
/** CNH is a separate document type with its own printed registration number. */
export function validateBrazilDriverLicense(front, back, today = new Date().toISOString().slice(0, 10)) {
    if (!cnhTitle.test(normalized(front)))
        throw new BrazilIdentityError('invalid');
    const fields = extractBrazilDriverLicenseSide(front);
    // The portrait side carries the main fields. Compare repeat identifiers on
    // the reverse when present, without mistaking the category table's dates for issue/expiry.
    const reverse = extractCnhIdentifiers(cnhLabels(back));
    for (const key of ['full_name', 'cpf', 'document_number']) {
        if (reverse[key] && fields[key] && fields[key] !== reverse[key])
            throw new BrazilIdentityError('mismatch');
    }
    const { date_of_birth: dob, issue_date: issued, expiry_date: expires } = fields;
    if (!fields.full_name || !fields.cpf || !validCPF(fields.cpf) || !fields.document_number ||
        /^([0-9])\1{10}$/.test(fields.document_number) ||
        !dob || dob < '1850-01-01' || dob > today || !issued || issued < dob || issued > today || !expires) {
        throw new BrazilIdentityError('invalid');
    }
    if (expires < issued)
        throw new BrazilIdentityError('invalid');
    if (expires < today)
        throw new BrazilIdentityError('expired');
    return { ...fields, document_type: 'br_cnh', issuing_country: 'BR' };
}
// OCR reads round/stroked uppercase letters as digits (JOÃO→J0AO, SILVA→S5LVA). Repair the
// classic confusions inside words that mix letters and digits before the alphabetic name
// validation; pure-number words stay untouched and keep failing the name shape.
const OCR_DIGIT_TO_LETTER = { '0': 'O', '1': 'I', '5': 'S' };
export function repairOcrNameDigits(value) {
    return value.replace(/[A-Z0-9]+/g, word => /[A-Z]/.test(word) && /\d/.test(word)
        ? word.replace(/[015]/g, digit => OCR_DIGIT_TO_LETTER[digit] ?? digit)
        : word);
}
// 卡头词不是姓名的一部分：从行尾收集姓名词时遇到即停止。
const NON_NAME_HEADER_WORDS = new Set([
    'REPUBLICA', 'FEDERATIVA', 'GOVERNO', 'ESTADO', 'SECRETARIA', 'SEGURANCA', 'PUBLICA',
    'POLICIA', 'CIVIL', 'CARTEIRA', 'IDENTIDADE', 'NACIONAL', 'ORGAO', 'EXPEDIDOR',
]);
// OCR 常把证件两栏合并到一行，姓名印在 'Nome / Name' 标签之前。从行尾向前收集
// 连接词（DE/DA/...）与不在卡头词表中的长词，收集到的后缀即为姓名候选。
function nameBeforeLabel(text) {
    for (const line of text.split('\n')) {
        const match = /NOME(?! SOCIAL)\b/.exec(line);
        if (!match || match.index === 0)
            continue;
        const words = line.slice(0, match.index).trim().split(/\s+/).filter(Boolean);
        const run = [];
        for (let i = words.length - 1; i >= 0; i--) {
            const word = words[i];
            if (/^(?:DE|DA|DO|DOS|DAS|E)$/.test(word) && run.length > 0) {
                run.unshift(word);
                continue;
            }
            if (word.length >= 3 && !NON_NAME_HEADER_WORDS.has(word) && /^[A-Z]+$/.test(word)) {
                run.unshift(word);
                continue;
            }
            break;
        }
        const candidate = run.join(' ');
        if (/^[A-Z][A-Z '\-]{3,119}$/.test(candidate) && candidate.split(/\s+/).length >= 2)
            return candidate;
    }
    return undefined;
}
export function extractBrazilIdentitySide(raw, kind) {
    // SEX and CPF are printed next to each other on CIN. A lone sex marker can
    // appear above the formatted CPF when OCR separates adjacent boxes.
    const text = normalized(raw)
        .replace(/^(REGISTRO[ \t]+GERAL)(?=\d)/gm, '$1 ')
        // Legacy cards can print the RG and issue date in adjacent columns.
        .replace(/^(REGISTRO[ \t]+GERAL[ \t.:]+[^\n]+?)[ \t]+(?=DATA[ \t]+D[AE][ \t]+(?:EXPEDICAO|EMISSAO)\b)/gm, '$1\n')
        .replace(/^(.*\bCPF\b[^\n]*)\n[ \t]*[MF][ \t]*\n(?=[ \t]*\d{3}\s*\.\s*\d{3}\s*\.\s*\d{3}\s*-\s*\d{2}\b)/gm, '$1\n');
    const cpfs = candidates(text, /\bCPF\b/).map(v => v.match(CPF_NUMBER_SHAPE)?.[0].replace(/\D/g, '') || null);
    if (kind === 'br_cin' && !cpfs.some(Boolean)) {
        // OCR can damage the bilingual CPF label while reading the number below it.
        const bilingualNumber = /^RE[A-Z]*[ \t]+GERAL[ \t]*-[ \t]*[A-Z]{2,4}[ \t]*\/[ \t]*[A-Z]+[ \t]+[A-Z]+[^\n]*\n[ \t]*(\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*-[ \t]*\d{2})(?=[ \t]|$)/gm;
        for (const [, printedNumber] of text.matchAll(bilingualNumber)) {
            if (validCPF(printedNumber))
                cpfs.push(printedNumber.replace(/\D/g, ''));
        }
    }
    if ((kind === 'br_cin' || kind === 'br_rg') && !cpfs.some(Boolean)) {
        // The printed CPF label is fragile: federal CIN omits it entirely, and OCR can mangle it
        // ('CPF'→'CR'). Fall back to a checksum-valid formatted number, accepting it only while
        // unique() keeps a single candidate; two distinct valid CPFs on one card stay a mismatch.
        for (const match of text.matchAll(/\b(\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*\.[ \t]*\d{3}[ \t]*[-/][ \t]*\d{2}|\d{9}[ \t]*\/[ \t]*\d{2})\b/g)) {
            const candidate = match[1].replace(/\D/g, '');
            if (validCPF(candidate))
                cpfs.push(candidate);
        }
    }
    const labeledName = unique(candidates(text, /^NOME(?!\s+SOCIAL)\b/).map(v => {
        const candidate = repairOcrNameDigits(v.split(/\s+(?:FILIACAO|DATA|CPF|NASCIMENTO|SEXO)\b/)[0].trim());
        return /^[A-Z][A-Z '\-]{3,119}$/.test(candidate) && candidate.split(/\s+/).length >= 2 && !nextLabel.test(candidate) ? candidate : null;
    }));
    const name = labeledName ?? (repairOcrNameDigits(nameBeforeLabel(text) ?? '') || undefined);
    const rg = unique(candidates(text, /^(?:REGISTRO\s+GERAL(?!\s*[-/]?\s*CPF)|R\.?G\.?)(?=\s|:|$)/).map(v => {
        // OCR can join the reissue count to a formatted RG or truncate VIA.
        const beforeReissue = v
            .replace(/(\b\d{2}(?:[ \t]*\.[ \t]*\d{3}){2}[ \t]*-[ \t]*[\dX])\d{1,2}[ \t]*VIA(?=\b|DATA).*/, '$1')
            .split(/[ \t]+\d{1,2}(?:[ \t]*[ªºA.])?[ \t]*V(?:IA(?=\b|DATA)|I?(?=[ \t]*(?:$|DATA\b)))/, 1)[0];
        const found = beforeReissue.match(/^(?:N[Oº°.]?\s*)?([A-Z]{0,3}[\s.-]*\d[\d.\s-]{3,18}[\dX])(?:\s|$)/)?.[1];
        const compact = found?.replace(/[.\s-]/g, '');
        return compact && /^[A-Z]{0,3}\d{4,12}[\dX]$/.test(compact) ? compact : null;
    }));
    const authorityValues = candidates(text, /ORGAO\s+(?:EXPEDIDOR|EMISSOR)/);
    const authority = (authorityValues.join('\n') + '\n' + text).match(/\b(?:SSP|SDS|SESP|SEJUSP|PC|PCMG|PCERJ|IFP|IIRGD|IGP|ITEP)(?:\s*[-/.]\s*|\s+)(AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b/);
    // State agencies have changed names over the years (e.g. GEJUSPC-MA).
    // Accept a clearly labelled issuer instead of inventing a fixed national list.
    const labelledAuthority = authorityValues.find(v => /^[A-Z][A-Z .\/-]{1,59}$/.test(v) && !nextLabel.test(v) && !/ISSUING AUTHORITY/.test(v));
    const labelledState = labelledAuthority?.match(/[-/.\s](AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO)\b/)?.[1];
    const state = authority?.[1] || labelledState || Object.entries(STATES).find(([name]) => new RegExp(`\\b(?:ESTADO D[AEO]|ESTADO D[AO]S)\\s+${name}\\b`).test(text))?.[1];
    const issuingAuthority = authority?.[0].replace(/\s+/g, '') || labelledAuthority || (state ? text.match(/SECRETARIA (?:D[AE] )?(?:ESTADO D[AE] )?SEGURANCA(?: PUBLICA)?|POLICIA (?:CIVIL|CIENTIFICA)|INSTITUTO DE IDENTIFICACAO/)?.[0] : undefined);
    return {
        full_name: name, cpf: unique(cpfs), rg,
        date_of_birth: unique(candidates(text, /(?:DATA\s+D[EO]\s+)?NASCIMENTO\b/).map(date)),
        issue_date: unique(candidates(text, /(?:DATA\s+D[AE]\s+)?(?:EXPEDICAO|EMISSAO)\b/).map(date)),
        expiry_date: unique(candidates(text, /(?:DATA\s+D[AE]\s+)?VALIDADE\b/).map(date)),
        issuing_state: state, issuing_authority: issuingAuthority, issuing_authority_explicit: !!authority || !!labelledAuthority,
        indefinite: /\bINDETERMINAD[AO]\b/.test(text),
    };
}
export function findBrazilIdentityTitle(text) {
    return normalized(text).match(/\bCARTEIRA\s*DE\s*\/?\s*IDENTIDADE\b(?:\s+NACIONAL\b)?/)?.[0];
}
export function conflictsWithBrazilDocumentType(raw, kind) {
    const text = normalized(raw);
    if (kind === 'br_cnh')
        return !!findBrazilIdentityTitle(text);
    if (cnhTitle.test(text))
        return true;
    return kind === 'br_rg' && (/\bCARTEIRA\s*DE\s*\/?\s*IDENTIDADE\s+NACIONAL\b/.test(text) || /\bREGISTRO\s+GERAL\s*[-/]?\s*CPF\b/.test(text));
}
/** Add explicitly labelled values read from the same reverse image without
 * replacing fields already extracted from the full image. */
export function mergeBrazilRgBackOcr(fullText, croppedText) {
    const full = extractBrazilIdentitySide(fullText);
    const crop = extractBrazilIdentitySide(croppedText);
    for (const field of ['full_name', 'cpf', 'rg', 'date_of_birth', 'issue_date', 'expiry_date', 'issuing_state']) {
        if (full[field] && crop[field] && full[field] !== crop[field])
            return fullText;
    }
    const additions = [];
    if (!full.rg && crop.rg)
        additions.push(`REGISTRO GERAL ${crop.rg}`);
    if (!full.issue_date && crop.issue_date)
        additions.push(`DATA DE EXPEDICAO ${crop.issue_date.split('-').reverse().join('/')}`);
    return additions.length ? [fullText, ...additions].join('\n') : fullText;
}
export function validateBrazilIdentity(front, back, kind, today = new Date().toISOString().slice(0, 10)) {
    const text = normalized(`${front}\n${back}`);
    const a = extractBrazilIdentitySide(front, kind), b = extractBrazilIdentitySide(back, kind);
    for (const key of ['full_name', 'cpf', 'rg', 'date_of_birth', 'issue_date', 'expiry_date', 'issuing_state']) {
        if (a[key] && b[key] && a[key] !== b[key])
            throw new BrazilIdentityError('mismatch');
    }
    // Report readable conflicting fields even when OCR misses the title.
    if (!findBrazilIdentityTitle(text) || cnhTitle.test(text))
        throw new BrazilIdentityError('invalid');
    const merged = Object.fromEntries(Object.keys(a).map(key => [key, a[key] || b[key]]));
    if (b.issuing_authority_explicit && !a.issuing_authority_explicit)
        merged.issuing_authority = b.issuing_authority;
    const { date_of_birth: dob, issue_date: issued, expiry_date: expires } = merged;
    if (!merged.full_name || !dob || dob > today || dob < '1850-01-01' || !issued || issued > today || issued < dob || !merged.issuing_state || !merged.issuing_authority)
        throw new BrazilIdentityError('invalid');
    if (merged.cpf && !validCPF(merged.cpf))
        throw new BrazilIdentityError('invalid');
    if (expires && (expires < issued || expires < today))
        throw new BrazilIdentityError('expired');
    if (kind === 'br_cin') {
        if (!merged.cpf)
            throw new BrazilIdentityError('invalid');
        // Printed expiry is authoritative; a missing date is allowed only for an
        // explicitly indefinite CIN issued at age >= 60. Never invent an expiry.
        if (!expires && !(merged.indefinite && Number(issued.slice(0, 4)) - Number(dob.slice(0, 4)) - (issued.slice(5) < dob.slice(5) ? 1 : 0) >= 60))
            throw new BrazilIdentityError('invalid');
    }
    else {
        if (!merged.rg || /IDENTIDADE\s+NACIONAL/.test(text) || /REGISTRO\s+GERAL\s*[-/]?\s*CPF/.test(text))
            throw new BrazilIdentityError('invalid');
        // Legacy RG transition exception: holders already 60 on 2022-03-01 (Decree 10.977, arts. 25/28).
        if (today >= '2032-03-01' && dob > '1962-03-01')
            throw new BrazilIdentityError('expired');
    }
    return { ...merged, document_type: kind, issuing_country: 'BR', document_number: kind === 'br_cin' ? merged.cpf : merged.rg };
}
