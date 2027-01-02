// Phones show the decimal separator of their own region on the numeric
// keypad, often a comma and no point; the API takes only a point.
//
// A comma counts only before one or two digits: "1,500" is more likely fifteen
// hundred than one and a half, so it stays as typed and fails validation.
export function normalizeAmount(v: string): string {
  return v.trim().replace(/^(\d+),(\d{1,2})$/, '$1.$2')
}

// isAmount: a positive decimal the API accepts as a price.
export function isAmount(v: string): boolean {
  const n = normalizeAmount(v)
  return /^\d+(\.\d{1,4})?$/.test(n) && Number(n) > 0
}
