import { mdiAccountGroupOutline, mdiHeartOutline, mdiHomeOutline, mdiMessageOutline, mdiPackageVariantClosed } from '@mdi/js'

export interface NavItem {
  name: string // route name
  icon: string
  label: string // i18n key
}

// Primary sections: tabs in the app bar on wide screens, the bottom bar on phones.
export const NAV_ITEMS: NavItem[] = [
  { name: 'home', icon: mdiHomeOutline, label: 'nav.feed' },
  { name: 'favorites', icon: mdiHeartOutline, label: 'nav.favorites' },
  { name: 'my-listings', icon: mdiPackageVariantClosed, label: 'nav.mine' },
  { name: 'conversations', icon: mdiMessageOutline, label: 'nav.messages' },
  { name: 'communities', icon: mdiAccountGroupOutline, label: 'nav.communities' },
]
