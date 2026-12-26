import {
  mdiBabyCarriage,
  mdiBookOpenPageVariantOutline,
  mdiCar,
  mdiDesk,
  mdiDogSide,
  mdiFlowerOutline,
  mdiHammerWrench,
  mdiHanger,
  mdiHomeOutline,
  mdiLaptop,
  mdiPotSteamOutline,
  mdiPuzzleOutline,
  mdiShapeOutline,
  mdiSofaOutline,
  mdiWashingMachine,
  mdiBasketball,
} from '@mdi/js'
// Shared with the backend (internal/catalog), so the lists cannot drift.
import catalog from '../../../internal/catalog/catalog.json'

export const CATEGORIES: readonly string[] = catalog.categories
export const CONDITIONS: readonly string[] = catalog.conditions

const icons: Record<string, string> = {
  furniture: mdiSofaOutline,
  electronics: mdiLaptop,
  appliances: mdiWashingMachine,
  home: mdiHomeOutline,
  kitchen: mdiPotSteamOutline,
  clothing: mdiHanger,
  kids: mdiBabyCarriage,
  books: mdiBookOpenPageVariantOutline,
  sports: mdiBasketball,
  hobby: mdiPuzzleOutline,
  garden: mdiFlowerOutline,
  tools: mdiHammerWrench,
  auto: mdiCar,
  pets: mdiDogSide,
  other: mdiShapeOutline,
}

export function categoryIcon(category: string): string {
  return icons[category] ?? mdiDesk
}
