// The currency list is shared with the backend (internal/money), so the SPA
// never offers a code the API would reject.
import data from '../../internal/money/currencies.json'

export interface CurrencyOption {
  code: string
  label: string
}

export const CURRENCY_CODES: readonly string[] = data.currencies.map((c) => c.code)

// minorUnits: digits after the decimal separator, 2 if the currency is unknown.
export function minorUnits(code: string | null | undefined): number {
  return data.currencies.find((c) => c.code === code)?.minor_units ?? 2
}

// Shown first; the rest follow in alphabetical order of their localized name.
export const POPULAR = ['RUB', 'USD', 'EUR', 'GBP', 'KZT', 'GEL', 'AMD', 'TRY', 'RSD', 'UAH', 'BYN']

export function currencyLabel(code: string, locale: string): string {
  let name: string | undefined
  try {
    name = new Intl.DisplayNames([locale], { type: 'currency' }).of(code)
  } catch {
    name = undefined
  }
  return name && name !== code ? `${code} — ${name}` : code
}

export function currencyOptions(locale: string): { popular: CurrencyOption[]; all: CurrencyOption[] } {
  const opt = (code: string) => ({ code, label: currencyLabel(code, locale) })
  const popular = POPULAR.filter((c) => CURRENCY_CODES.includes(c)).map(opt)
  const all = CURRENCY_CODES.map(opt).sort((a, b) => a.label.localeCompare(b.label, locale))
  return { popular, all }
}
