'use client';

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useSyncExternalStore,
} from 'react';

export type Lang = 'tr' | 'en';

export const LANG_STORAGE_KEY = 'buildbid_lang';

const en = {
  // Common
  'common.loading': 'Loading...',
  'common.save': 'Save',
  'common.saving': 'Saving...',
  'common.cancel': 'Cancel',
  'common.delete': 'Delete',
  'common.remove': 'Remove',
  'common.edit': 'Edit',
  'common.close': 'Close',
  'common.refresh': 'Refresh',
  'common.search': 'Search...',
  'common.back': 'Back',
  'common.actions': 'Actions',
  'common.status': 'Status',
  'common.total': 'Total',
  'common.code': 'Code',
  'common.unit': 'Unit',
  'common.quantity': 'Qty',
  'common.price': 'Unit Price',
  'common.description': 'Description',
  'common.date': 'Date',
  'common.all': 'All',
  'common.none': 'None',
  'common.light': 'Light',
  'common.dark': 'Dark',
  'common.show': 'Show',
  'common.hide': 'Hide',
  'common.yes': 'Yes',
  'common.no': 'No',
  'common.view': 'View',
  'common.inspect': 'Inspect',
  'common.importCsv': 'Import CSV',
  'common.upload': 'Upload',
  'common.uploading': 'Uploading...',
  'common.submitting': 'Submitting...',
  'common.send': 'Send',
  'common.sending': 'Sending...',
  'common.markRead': 'Mark read',
  'common.markAllRead': 'Mark all read',
  'common.optional': 'Optional',
  'common.required': 'Required',
  'common.or': 'or',

  // Roles
  'role.ADMIN': 'Admin',
  'role.LANDOWNER': 'Landowner',
  'role.CONTRACTOR': 'Contractor',

  // TopNav
  'nav.adminConsole': 'Admin Console',
  'nav.reviewQueue': 'Review Queue',
  'nav.chat': 'Chat',
  'nav.workspaceStep': '1. Workspace & Upload',
  'nav.tapuStep': '2. Tapu Analysis',
  'nav.matrixStep': '3. Comparison Matrix',
  'nav.profileTitle': 'Company Profile & Logo',
  'nav.logout': 'Logout',
  'nav.switchLight': 'Switch to light mode',
  'nav.switchDark': 'Switch to dark mode',
  'nav.alerts': 'Alerts',
  'nav.notifications': 'Notifications',
  'nav.noNotifications': 'No notifications yet.',
  'nav.viewTender': 'View Tender →',
  'nav.openTender': 'Open tender',
  'nav.dismissAlert': 'Dismiss alert',
  'nav.loadingWorkspace': 'Loading workspace...',

  // Command Palette & Onboarding
  'palette.trigger': 'Quick Jump',
  'palette.placeholder': 'Jump to a page or action...',
  'palette.empty': 'No matching actions.',
  'palette.tenders': 'Tenders Dashboard',
  'palette.contractor': 'Contractor Portal',
  'palette.review': 'Review Queue',
  'palette.chat': 'Tender Chat',
  'palette.profile': 'Company Profile & Logo',
  'palette.admin': 'Admin Console',
  'onboarding.title': 'Getting Started',
  'onboarding.dismiss': 'Dismiss',

  // Auth (Login, Signup, Forgot Password)
  'auth.portalBadge': 'BuildBid Procurement Portal',
  'auth.signIn': 'Sign In',
  'auth.signingIn': 'Signing In...',
  'auth.signInSubtitle': 'Sign in with your email and password to access your workspace',
  'auth.email': 'Email Address',
  'auth.password': 'Password',
  'auth.passwordPlaceholder': 'Enter your password',
  'auth.forgotPassword': 'Forgot password?',
  'auth.changePassword': 'Change password',
  'auth.needAccount': 'Need an account?',
  'auth.createAccountLink': 'Create an account',
  'auth.alreadyHaveAccount': 'Already have an account?',
  'auth.backToSignIn': 'Back to Sign In',
  'auth.createTitle': 'Create BuildBid Account',
  'auth.createSubtitle': "We'll verify your email address with a 6-digit code before activating your account.",
  'auth.fullName': 'Full Name',
  'auth.role': 'Account Role',
  'auth.roleLandowner': 'Landowner (Create & Manage Tenders)',
  'auth.roleContractor': 'Contractor (Lookup Tenders & Submit Bids)',
  'auth.companyNameOptional': 'Company Name (Optional)',
  'auth.passwordRule': 'Min 10 chars, uppercase, lowercase, digit',
  'auth.sendCode': 'Send Verification Code',
  'auth.sendingCode': 'Sending Verification Code...',
  'auth.verifyTitle': 'Verify your email',
  'auth.verifySubtitle': 'Enter the 6-digit code sent to',
  'auth.codeExpires': 'Code expires in 10 minutes',
  'auth.verifyAndCreate': 'Verify & Create Account',
  'auth.verifying': 'Verifying...',
  'auth.editDetails': 'Edit details',
  'auth.changeEmail': 'Change email',
  'auth.resendIn': 'Resend in {seconds}s',
  'auth.resendCode': 'Resend code',
  'auth.stepDetails': '1. Details',
  'auth.stepVerifyEmail': '2. Verify Email',
  'auth.stepEmail': '1. Email',
  'auth.stepResetPassword': '2. Reset Password',
  'auth.forgotTitle': 'Forgot Password',
  'auth.forgotSubtitle': "Enter your account email and we'll send a 6-digit code to reset your password.",
  'auth.sendResetCode': 'Send Reset Code',
  'auth.sendingResetCode': 'Sending Reset Code...',
  'auth.resetTitle': 'Reset your password',
  'auth.newPassword': 'New Password',
  'auth.confirmNewPassword': 'Confirm New Password',
  'auth.resetButton': 'Reset Password',
  'auth.resetting': 'Resetting Password...',
  'auth.passwordUpdatedTitle': 'Password updated',
  'auth.passwordUpdatedBody': 'Your password has been reset securely. Sign in with your new password.',
  'auth.goToSignIn': 'Go to Sign In',
  'auth.rememberedPassword': 'Remembered your password?',
  'auth.currentPassword': 'Current Password',
  'auth.updatePassword': 'Update Password',
  'auth.updatingPassword': 'Updating...',

  // Home / Tenders Dashboard
  'home.title': 'Tender Workspaces',
  'home.subtitle': 'Create tenders, review contractor bids, analyze Tapu deeds, and compare costs.',
  'home.newTender': '+ New Tender',
  'home.noTenders': 'No tenders yet.',
  'home.noTendersHint': 'Create your first tender workspace to upload Master BOQ and receive bids.',
  'home.createTender': 'Create Tender',
  'home.openWorkspace': 'Open Workspace',
  'home.unreadAlerts': '{count} unread',
  'home.projectCode': 'Tender Code',
  'home.projectTitle': 'Project Title',
  'home.clientName': 'Client / Owner',
  'home.location': 'Location',
  'home.currency': 'Currency',
  'home.deadline': 'Bid Deadline',

  // Workspace
  'ws.backToTenders': '← Back to Tenders',
  'ws.tapuAnalysis': 'Tapu Analysis',
  'ws.openMatrix': 'Open Comparison Matrix →',
  'ws.deleteTender': 'Delete Tender',
  'ws.masterBoq': 'Master BOQ Items',
  'ws.noBoq': 'No Master BOQ items imported yet.',
  'ws.uploadBoq': 'Upload Master BOQ',
  'ws.uploadQuote': 'Upload Quotation',
  'ws.ownerQuotes': 'Owner-Uploaded Quotations',
  'ws.contractorQuotes': 'Contractor-Submitted Quotations',
  'ws.noOwnerQuotes': 'No owner-uploaded quotations yet.',
  'ws.noContractorQuotes': 'No contractor quotations submitted yet.',
  'ws.smartMatchAll': 'Smart Match All Bids',
  'ws.smartMatching': 'Running Smart Match...',
  'ws.smartMatch': 'Smart Match',
  'ws.rerunSmartMatch': 'Re-run Smart Match',
  'ws.smartMatched': 'Smart Matched',
  'ws.pendingReview': 'Pending Review',
  'ws.matchingHint': 'Matches every bid against the {count} Master BOQ items in one click.',
  'ws.sortBids': 'Sort bids:',
  'ws.sortNewest': 'Newest First',
  'ws.sortOldest': 'Oldest First',
  'ws.sortNameAsc': 'Company Name (A–Z)',
  'ws.sortTotalAsc': 'Total Price (Low → High)',
  'ws.sortTotalDesc': 'Total Price (High → Low)',
  'ws.activityLog': 'Activity Log',
  'ws.activitySubtitle': 'Tracks which bids were added, deleted, or matched for this tender and when.',
  'ws.noActivity': 'No bid activity recorded yet.',
  'ws.bidAdded': 'Bid Added',
  'ws.bidDeleted': 'Bid Deleted',
  'ws.uploadedByOwner': 'Uploaded by Owner',
  'ws.submittedByContractor': 'Submitted by Contractor',
  'ws.lineItems': '{count} line items',

  // Contractor Portal
  'contractor.title': 'Contractor Portal',
  'contractor.subtitle': 'Join open tenders, verify your materials, and submit structured bids.',
  'contractor.liveFeed': 'Live Open Tenders',
  'contractor.lookupCode': 'Lookup by Tender Code',
  'contractor.joinTender': 'Join Tender',
  'contractor.joined': 'Joined',
  'contractor.joinedTenders': 'My Joined Tenders',
  'contractor.myBids': 'My Submitted Bids',
  'contractor.watchlist': 'Watchlist',
  'contractor.uploadBid': 'Upload Quotation',
  'contractor.bidBuilder': 'Bid Builder (Drafts)',
  'contractor.inventory': 'My Material Inventory / Warehouse',
  'contractor.inventorySubtitle': 'Your private material table. Uploaded PDF/CSV bid items are checked against this table before submission.',
  'contractor.precheckTitle': 'Warehouse Pre-Check',
  'contractor.checkInventory': 'Check Against My Inventory',
  'contractor.checking': 'Checking...',
  'contractor.companyLabel': 'Contractor / Company Name',
  'contractor.addMaterial': '+ Add Material',
  'contractor.materialName': 'Material name (e.g. C30 Concrete)',
  'contractor.stockQty': 'Stock qty',
  'contractor.inStock': 'In stock',
  'contractor.missing': 'Missing',

  // Profile
  'profile.title': 'Company Profile & Logo',
  'profile.subtitle': 'Manage your account name, company logo, and registered company names used automatically in bids.',
  'profile.logoSection': 'Company Logo',
  'profile.uploadLogo': 'Upload Logo',
  'profile.logoHint': 'PNG, JPEG, WebP, or GIF up to 2 MB. Shown on your profile, chat, and submitted bids.',
  'profile.accountDetails': 'Account Details',
  'profile.fullNameFallback': 'Full Name (used as fallback if no company is set)',
  'profile.saveName': 'Save Name',
  'profile.companiesTitle': 'Registered Companies',
  'profile.companiesHint': 'When submitting a bid: if you have 1 company it is filled automatically; if you have multiple you can select which one to use; if none your account name is used.',
  'profile.noCompanies': 'No company registered yet. Bids will automatically use',
  'profile.defaultBadge': 'Default',
  'profile.setDefault': 'Set Default',
  'profile.addCompany': '+ Add Company',
  'profile.addCompanyPlaceholder': 'Add a company name (e.g., Demir Construction Co.)',

  // Chat
  'chat.title': 'Tender Chat',
  'chat.active': 'Active',
  'chat.archived': 'Archived',
  'chat.readOnly': 'Read-only',
  'chat.readOnlyBanner': 'This conversation is archived and read-only. Notifications and new messages are disabled.',
  'chat.searchPlaceholder': 'Search tender or contact...',
  'chat.selectPrompt': 'Select a tender conversation',
  'chat.selectHint': 'Choose a thread on the left to message directly with the landowner or contractor for that tender.',
  'chat.messagePlaceholder': 'Write a message... (Enter to send, Shift+Enter for newline)',
  'chat.noThreads': 'No conversations yet.',
  'chat.noMessages': 'No messages yet. Say hello to start the conversation.',
  'chat.mute': 'Mute',
  'chat.unmute': 'Unmute',
  'chat.archive': 'Archive',
  'chat.report': 'Report',
  'chat.reply': 'Reply',
  'chat.typing': 'typing...',

  // Review Queue / Comparison / Reconcile / Tapu / Admin
  'review.title': 'Review Queue',
  'review.subtitle': 'Approve, override, or discard pending AI match candidates across your tenders.',
  'comparison.title': 'Comparison Matrix',
  'comparison.exportPdf': 'Export PDF',
  'reconcile.title': 'BOQ Reconciliation',
  'reconcile.approveAll': 'Approve All',
  'reconcile.discardAll': 'Discard All',
  'reconcile.hint': 'Click "Smart Match" above to generate matches.',
  'tapu.title': 'Title Deed (Tapu) Analysis',
  'admin.title': 'Admin Console',
  'admin.users': 'Users',
  'admin.tenders': 'Tenders',
  'admin.stats': 'Statistics',
  'admin.searchUsers': 'Search name, email, or company...',
};

export type TranslationKey = keyof typeof en;

const tr: Record<TranslationKey, string> = {
  // Common
  'common.loading': 'Yükleniyor...',
  'common.save': 'Kaydet',
  'common.saving': 'Kaydediliyor...',
  'common.cancel': 'İptal',
  'common.delete': 'Sil',
  'common.remove': 'Kaldır',
  'common.edit': 'Düzenle',
  'common.close': 'Kapat',
  'common.refresh': 'Yenile',
  'common.search': 'Ara...',
  'common.back': 'Geri',
  'common.actions': 'İşlemler',
  'common.status': 'Durum',
  'common.total': 'Toplam',
  'common.code': 'Kod',
  'common.unit': 'Birim',
  'common.quantity': 'Miktar',
  'common.price': 'Birim Fiyat',
  'common.description': 'Açıklama',
  'common.date': 'Tarih',
  'common.all': 'Tümü',
  'common.none': 'Yok',
  'common.light': 'Açık',
  'common.dark': 'Koyu',
  'common.show': 'Göster',
  'common.hide': 'Gizle',
  'common.yes': 'Evet',
  'common.no': 'Hayır',
  'common.view': 'Görüntüle',
  'common.inspect': 'İncele',
  'common.importCsv': 'CSV İçe Aktar',
  'common.upload': 'Yükle',
  'common.uploading': 'Yükleniyor...',
  'common.submitting': 'Gönderiliyor...',
  'common.send': 'Gönder',
  'common.sending': 'Gönderiliyor...',
  'common.markRead': 'Okundu',
  'common.markAllRead': 'Tümünü okundu yap',
  'common.optional': 'İsteğe bağlı',
  'common.required': 'Zorunlu',
  'common.or': 'veya',

  // Roles
  'role.ADMIN': 'Yönetici',
  'role.LANDOWNER': 'Arsa Sahibi',
  'role.CONTRACTOR': 'Yüklenici',

  // TopNav
  'nav.adminConsole': 'Yönetim Paneli',
  'nav.reviewQueue': 'İnceleme Kuyruğu',
  'nav.chat': 'Sohbet',
  'nav.workspaceStep': '1. Çalışma Alanı & Yükleme',
  'nav.tapuStep': '2. Tapu Analizi',
  'nav.matrixStep': '3. Karşılaştırma Matrisi',
  'nav.profileTitle': 'Firma Profili & Logo',
  'nav.logout': 'Çıkış Yap',
  'nav.switchLight': 'Açık temaya geç',
  'nav.switchDark': 'Koyu temaya geç',
  'nav.alerts': 'Bildirimler',
  'nav.notifications': 'Bildirimler',
  'nav.noNotifications': 'Henüz bildirim yok.',
  'nav.viewTender': 'İhaleyi Gör →',
  'nav.openTender': 'İhaleyi aç',
  'nav.dismissAlert': 'Bildirimi kapat',
  'nav.loadingWorkspace': 'Çalışma alanı yükleniyor...',

  // Command Palette & Onboarding
  'palette.trigger': 'Hızlı Geçiş',
  'palette.placeholder': 'Sayfa veya işlem ara...',
  'palette.empty': 'Eşleşen sonuç yok.',
  'palette.tenders': 'İhaleler Paneli',
  'palette.contractor': 'Yüklenici Portalı',
  'palette.review': 'İnceleme Kuyruğu',
  'palette.chat': 'İhale Sohbeti',
  'palette.profile': 'Firma Profili & Logo',
  'palette.admin': 'Yönetim Paneli',
  'onboarding.title': 'Başlangıç Rehberi',
  'onboarding.dismiss': 'Kapat',

  // Auth
  'auth.portalBadge': 'BuildBid İhale Portalı',
  'auth.signIn': 'Giriş Yap',
  'auth.signingIn': 'Giriş Yapılıyor...',
  'auth.signInSubtitle': 'Çalışma alanınıza erişmek için e-posta ve şifrenizle giriş yapın',
  'auth.email': 'E-posta Adresi',
  'auth.password': 'Şifre',
  'auth.passwordPlaceholder': 'Şifrenizi girin',
  'auth.forgotPassword': 'Şifremi unuttum?',
  'auth.changePassword': 'Şifre değiştir',
  'auth.needAccount': 'Hesabınız yok mu?',
  'auth.createAccountLink': 'Hesap oluştur',
  'auth.alreadyHaveAccount': 'Zaten hesabınız var mı?',
  'auth.backToSignIn': 'Girişe Dön',
  'auth.createTitle': 'BuildBid Hesabı Oluştur',
  'auth.createSubtitle': 'Hesabınızı etkinleştirmeden önce e-posta adresinize 6 haneli doğrulama kodu göndereceğiz.',
  'auth.fullName': 'Ad Soyad',
  'auth.role': 'Hesap Rolü',
  'auth.roleLandowner': 'Arsa Sahibi (İhale Oluştur & Yönet)',
  'auth.roleContractor': 'Yüklenici (İhale Bul & Teklif Ver)',
  'auth.companyNameOptional': 'Firma Adı (İsteğe Bağlı)',
  'auth.passwordRule': 'En az 10 karakter, büyük harf, küçük harf ve rakam',
  'auth.sendCode': 'Doğrulama Kodu Gönder',
  'auth.sendingCode': 'Kod Gönderiliyor...',
  'auth.verifyTitle': 'E-postanızı doğrulayın',
  'auth.verifySubtitle': 'Şu adrese gönderilen 6 haneli kodu girin:',
  'auth.codeExpires': 'Kod 10 dakika geçerlidir',
  'auth.verifyAndCreate': 'Doğrula ve Hesap Oluştur',
  'auth.verifying': 'Doğrulanıyor...',
  'auth.editDetails': 'Bilgileri düzenle',
  'auth.changeEmail': 'E-postayı değiştir',
  'auth.resendIn': '{seconds} sn sonra tekrar gönder',
  'auth.resendCode': 'Kodu tekrar gönder',
  'auth.stepDetails': '1. Bilgiler',
  'auth.stepVerifyEmail': '2. E-posta Doğrulama',
  'auth.stepEmail': '1. E-posta',
  'auth.stepResetPassword': '2. Şifre Sıfırlama',
  'auth.forgotTitle': 'Şifremi Unuttum',
  'auth.forgotSubtitle': 'Hesabınızın e-posta adresini girin; şifrenizi sıfırlamanız için 6 haneli kod gönderelim.',
  'auth.sendResetCode': 'Sıfırlama Kodu Gönder',
  'auth.sendingResetCode': 'Kod Gönderiliyor...',
  'auth.resetTitle': 'Şifrenizi sıfırlayın',
  'auth.newPassword': 'Yeni Şifre',
  'auth.confirmNewPassword': 'Yeni Şifre (Tekrar)',
  'auth.resetButton': 'Şifreyi Sıfırla',
  'auth.resetting': 'Sıfırlanıyor...',
  'auth.passwordUpdatedTitle': 'Şifre güncellendi',
  'auth.passwordUpdatedBody': 'Şifreniz güvenle sıfırlandı. Yeni şifrenizle giriş yapabilirsiniz.',
  'auth.goToSignIn': 'Giriş Ekranına Git',
  'auth.rememberedPassword': 'Şifrenizi hatırladınız mı?',
  'auth.currentPassword': 'Mevcut Şifre',
  'auth.updatePassword': 'Şifreyi Güncelle',
  'auth.updatingPassword': 'Güncelleniyor...',

  // Home / Tenders Dashboard
  'home.title': 'İhale Çalışma Alanları',
  'home.subtitle': 'İhale oluşturun, yüklenici tekliflerini inceleyin, Tapu analizi yapın ve maliyetleri karşılaştırın.',
  'home.newTender': '+ Yeni İhale',
  'home.noTenders': 'Henüz ihale yok.',
  'home.noTendersHint': 'Ana metraj (BOQ) yüklemek ve teklif almak için ilk ihalenizi oluşturun.',
  'home.createTender': 'İhale Oluştur',
  'home.openWorkspace': 'Çalışma Alanını Aç',
  'home.unreadAlerts': '{count} okunmamış',
  'home.projectCode': 'İhale Kodu',
  'home.projectTitle': 'Proje Başlığı',
  'home.clientName': 'İşveren / Mal Sahibi',
  'home.location': 'Konum',
  'home.currency': 'Para Birimi',
  'home.deadline': 'Son Teklif Tarihi',

  // Workspace
  'ws.backToTenders': '← İhalelere Dön',
  'ws.tapuAnalysis': 'Tapu Analizi',
  'ws.openMatrix': 'Karşılaştırma Matrisi →',
  'ws.deleteTender': 'İhaleyi Sil',
  'ws.masterBoq': 'Ana Metraj (BOQ) Kalemleri',
  'ws.noBoq': 'Henüz ana metraj kalemi yüklenmedi.',
  'ws.uploadBoq': 'Ana Metraj Yükle',
  'ws.uploadQuote': 'Teklif Yükle',
  'ws.ownerQuotes': 'Mal Sahibi Tarafından Yüklenen Teklifler',
  'ws.contractorQuotes': 'Yükleniciler Tarafından Gönderilen Teklifler',
  'ws.noOwnerQuotes': 'Henüz mal sahibi tarafından yüklenen teklif yok.',
  'ws.noContractorQuotes': 'Henüz yüklenici teklifi gönderilmedi.',
  'ws.smartMatchAll': 'Tüm Teklifleri Smart Match Yap',
  'ws.smartMatching': 'Smart Match Çalışıyor...',
  'ws.smartMatch': 'Smart Match',
  'ws.rerunSmartMatch': 'Smart Match Yenile',
  'ws.smartMatched': 'Eşleştirildi',
  'ws.pendingReview': 'İnceleme Bekliyor',
  'ws.matchingHint': 'Tüm teklifleri tek tıkla {count} ana metraj kalemiyle eşleştirir.',
  'ws.sortBids': 'Sıralama:',
  'ws.sortNewest': 'En Yeni Üstte',
  'ws.sortOldest': 'En Eski Üstte',
  'ws.sortNameAsc': 'Firma Adı (A–Z)',
  'ws.sortTotalAsc': 'Toplam Fiyat (Artan)',
  'ws.sortTotalDesc': 'Toplam Fiyat (Azalan)',
  'ws.activityLog': 'Aktivite Günlüğü',
  'ws.activitySubtitle': 'Bu ihaleye hangi teklifin ne zaman eklendiğini, silindiğini veya eşleştirildiğini gösterir.',
  'ws.noActivity': 'Henüz teklif aktivitesi kaydedilmedi.',
  'ws.bidAdded': 'Teklif Eklendi',
  'ws.bidDeleted': 'Teklif Silindi',
  'ws.uploadedByOwner': 'Mal Sahibi Yükledi',
  'ws.submittedByContractor': 'Yüklenici Gönderdi',
  'ws.lineItems': '{count} kalem',

  // Contractor Portal
  'contractor.title': 'Yüklenici Portalı',
  'contractor.subtitle': 'Açık ihalelere katılın, malzeme deponuzu doğrulayın ve teklif gönderin.',
  'contractor.liveFeed': 'Canlı Açık İhaleler',
  'contractor.lookupCode': 'İhale Koduyla Ara',
  'contractor.joinTender': 'İhaleye Katıl',
  'contractor.joined': 'Katıldınız',
  'contractor.joinedTenders': 'Katıldığım İhaleler',
  'contractor.myBids': 'Gönderdiğim Teklifler',
  'contractor.watchlist': 'Takip Listesi',
  'contractor.uploadBid': 'Teklif Yükle',
  'contractor.bidBuilder': 'Teklif Oluşturucu (Taslaklar)',
  'contractor.inventory': 'Malzeme Depom / Envanter',
  'contractor.inventorySubtitle': 'Size özel malzeme tablosu. Yüklenen PDF/CSV teklif kalemleri gönderim öncesi bu tabloda kontrol edilir.',
  'contractor.precheckTitle': 'Depo Ön Kontrolü',
  'contractor.checkInventory': 'Depomla Karşılaştır',
  'contractor.checking': 'Kontrol Ediliyor...',
  'contractor.companyLabel': 'Yüklenici / Firma Adı',
  'contractor.addMaterial': '+ Malzeme Ekle',
  'contractor.materialName': 'Malzeme adı (örn. C30 Beton)',
  'contractor.stockQty': 'Stok miktarı',
  'contractor.inStock': 'Depoda var',
  'contractor.missing': 'Eksik',

  // Profile
  'profile.title': 'Firma Profili ve Logo',
  'profile.subtitle': 'Hesap adınızı, şirket logonuzu ve tekliflerde otomatik gelecek kayıtlı şirket adlarınızı yönetin.',
  'profile.logoSection': 'Şirket Logosu',
  'profile.uploadLogo': 'Logo Yükle',
  'profile.logoHint': 'En fazla 2 MB PNG, JPEG, WebP veya GIF. Profilinizde, sohbette ve tekliflerinizde görünür.',
  'profile.accountDetails': 'Hesap Bilgileri',
  'profile.fullNameFallback': 'Ad Soyad (şirket adı yoksa tekliflerde kullanılır)',
  'profile.saveName': 'Adı Kaydet',
  'profile.companiesTitle': 'Kayıtlı Şirketler',
  'profile.companiesHint': 'Teklif verirken: 1 şirket varsa otomatik gelir; birden fazlaysa seçim yapılır; yoksa kullanıcı adınız kullanılır.',
  'profile.noCompanies': 'Henüz şirket eklenmedi. Tekliflerde otomatik olarak şu ad kullanılacak:',
  'profile.defaultBadge': 'Varsayılan',
  'profile.setDefault': 'Varsayılan Yap',
  'profile.addCompany': '+ Şirket Ekle',
  'profile.addCompanyPlaceholder': 'Şirket adı ekleyin (örn. Demir İnşaat A.Ş.)',

  // Chat
  'chat.title': 'İhale Sohbeti',
  'chat.active': 'Aktif',
  'chat.archived': 'Arşivlenmiş',
  'chat.readOnly': 'Salt okunur',
  'chat.readOnlyBanner': 'Bu sohbet arşivlenmiştir ve salt okunurdur. Bildirimler ve yeni mesajlar kapalıdır.',
  'chat.searchPlaceholder': 'İhale veya kişi ara...',
  'chat.selectPrompt': 'Bir ihale sohbeti seçin',
  'chat.selectHint': 'Arsa sahibi veya yükleniciyle doğrudan mesajlaşmak için soldan bir sohbet seçin.',
  'chat.messagePlaceholder': 'Mesaj yazın... (Göndermek için Enter, yeni satır için Shift+Enter)',
  'chat.noThreads': 'Henüz sohbet yok.',
  'chat.noMessages': 'Henüz mesaj yok. Sohbeti başlatmak için merhaba deyin.',
  'chat.mute': 'Sessize al',
  'chat.unmute': 'Sesi aç',
  'chat.archive': 'Arşivle',
  'chat.report': 'Raporla',
  'chat.reply': 'Yanıtla',
  'chat.typing': 'yazıyor...',

  // Review Queue / Comparison / Reconcile / Tapu / Admin
  'review.title': 'İnceleme Kuyruğu',
  'review.subtitle': 'İhalelerinizde bekleyen yapay zekâ eşleşme adaylarını onaylayın, değiştirin veya reddedin.',
  'comparison.title': 'Karşılaştırma Matrisi',
  'comparison.exportPdf': 'PDF Dışa Aktar',
  'reconcile.title': 'BOQ Eşleştirme',
  'reconcile.approveAll': 'Tümünü Onayla',
  'reconcile.discardAll': 'Tümünü Reddet',
  'reconcile.hint': 'Eşleşme üretmek için yukarıdan "Smart Match" butonuna tıklayın.',
  'tapu.title': 'Tapu Analizi',
  'admin.title': 'Yönetim Paneli',
  'admin.users': 'Kullanıcılar',
  'admin.tenders': 'İhaleler',
  'admin.stats': 'İstatistikler',
  'admin.searchUsers': 'Ad, e-posta veya şirket ara...',
};

const dictionaries: Record<Lang, Record<TranslationKey, string>> = { en, tr };

interface I18nContextValue {
  lang: Lang;
  setLang: (next: Lang) => void;
  toggleLang: () => void;
  t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
}

const I18nContext = createContext<I18nContextValue>({
  lang: 'tr',
  setLang: () => {},
  toggleLang: () => {},
  t: (key) => en[key] ?? key,
});

const langListeners = new Set<() => void>();

function subscribeLang(listener: () => void): () => void {
  langListeners.add(listener);
  const onStorage = (e: StorageEvent) => {
    if (e.key === LANG_STORAGE_KEY) listener();
  };
  if (typeof window !== 'undefined') {
    window.addEventListener('storage', onStorage);
  }
  return () => {
    langListeners.delete(listener);
    if (typeof window !== 'undefined') {
      window.removeEventListener('storage', onStorage);
    }
  };
}

function getLangSnapshot(): Lang {
  if (typeof window === 'undefined') return 'en';
  try {
    const saved = window.localStorage.getItem(LANG_STORAGE_KEY);
    return saved === 'tr' || saved === 'en' ? saved : 'en';
  } catch {
    return 'en';
  }
}

function getServerLangSnapshot(): Lang {
  return 'en';
}

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const lang = useSyncExternalStore(
    subscribeLang,
    getLangSnapshot,
    getServerLangSnapshot
  );

  useEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const setLang = useCallback((next: Lang) => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = next;
    }
    try {
      window.localStorage.setItem(LANG_STORAGE_KEY, next);
    } catch {
      // ignore storage errors
    }
    langListeners.forEach((listener) => listener());
  }, []);

  const toggleLang = useCallback(() => {
    setLang(lang === 'tr' ? 'en' : 'tr');
  }, [lang, setLang]);

  const t = useCallback(
    (key: TranslationKey, vars?: Record<string, string | number>) => {
      let text = dictionaries[lang][key] ?? en[key] ?? key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          text = text.replaceAll(`{${k}}`, String(v));
        }
      }
      return text;
    },
    [lang]
  );

  const value = useMemo(
    () => ({ lang, setLang, toggleLang, t }),
    [lang, setLang, toggleLang, t]
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  const lang = useSyncExternalStore(
    subscribeLang,
    getLangSnapshot,
    getServerLangSnapshot
  );

  const t = useCallback(
    (key: TranslationKey, vars?: Record<string, string | number>) => {
      let text = dictionaries[lang][key] ?? en[key] ?? key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          text = text.replaceAll(`{${k}}`, String(v));
        }
      }
      return text;
    },
    [lang]
  );

  return useMemo(
    () => ({
      lang,
      setLang: ctx.setLang,
      toggleLang: ctx.toggleLang,
      t,
    }),
    [lang, ctx.setLang, ctx.toggleLang, t]
  );
}
