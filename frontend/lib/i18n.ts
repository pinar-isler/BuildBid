export type Locale = 'en' | 'tr';

const DICTIONARY: Record<Locale, Record<string, string>> = {
  en: {
    'nav.tenders': 'Tenders',
    'nav.review': 'Review',
    'nav.chat': 'Chat',
    'nav.contractor': 'Contractor Portal',
    'nav.profile': 'Profile',
    'nav.admin': 'Admin',
    'cmd.placeholder': 'Jump to a page...',
    'cmd.empty': 'No matching commands.',
    'onboarding.title': 'Getting Started',
    'onboarding.dismiss': 'Dismiss checklist',
  },
  tr: {
    'nav.tenders': 'İhaleler',
    'nav.review': 'İnceleme',
    'nav.chat': 'Mesajlar',
    'nav.contractor': 'Müteahhit Paneli',
    'nav.profile': 'Profil',
    'nav.admin': 'Yönetim',
    'cmd.placeholder': 'Sayfaya git...',
    'cmd.empty': 'Eşleşen komut yok.',
    'onboarding.title': 'Başlangıç Adımları',
    'onboarding.dismiss': 'Listeyi gizle',
  },
};

export function getSavedLocale(): Locale {
  if (typeof window === 'undefined') return 'en';
  try {
    return window.localStorage.getItem('buildbid_locale') === 'tr' ? 'tr' : 'en';
  } catch {
    return 'en';
  }
}

export function setSavedLocale(locale: Locale): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem('buildbid_locale', locale);
  } catch {
    // ignore storage errors
  }
}

export function t(key: string, locale: Locale = 'en'): string {
  return DICTIONARY[locale]?.[key] ?? DICTIONARY.en[key] ?? key;
}
