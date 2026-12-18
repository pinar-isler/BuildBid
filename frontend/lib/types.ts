export interface SessionUser {
  id: number;
  full_name: string;
  email: string;
  role: string;
  company_name?: string;
  company_logo_url?: string;
}

export interface NotificationItem {
  id: number;
  project_id?: number;
  quotation_id?: number;
  type?: string;
  title: string;
  body?: string;
  message?: string;
  is_read: boolean;
  link?: string;
  link_path?: string;
  created_at?: string;
}

export interface TenderSummary {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  location?: string;
  currency: string;
  status: string;
  submission_deadline?: string | null;
  published_at?: string | null;
  closed_at?: string | null;
  awarded_quotation_id?: number | null;
  awarded_at?: string | null;
  award_note?: string;
  created_at?: string;
  joined?: boolean;
}

export interface MasterBOQItem {
  id: number;
  item_code: string;
  description: string;
  unit_of_measure: string;
  estimated_quantity: number;
  estimated_unit_price: number;
}

export interface QuotationItemSummary {
  id: number;
  match_status: string | null;
}

export interface VendorQuotation {
  id: number;
  quotation_id: string;
  vendor_name: string;
  total_quoted_amount: number;
  extraction_status: string;
  submitted_by_user_id: number | null;
  contractor_id: number | null;
  submitted_by_role: string;
  submitted_by_username: string;
  quotation_items: QuotationItemSummary[];
}

export interface ProjectDetail {
  id: number;
  owner_id: number | null;
  project_id: string;
  title: string;
  client_name: string;
  location: string;
  currency: string;
  status: string;
  submission_deadline?: string | null;
  published_at?: string | null;
  closed_at?: string | null;
  awarded_quotation_id?: number | null;
  awarded_at?: string | null;
  award_note?: string;
  master_boq_items: MasterBOQItem[];
  vendor_quotations: VendorQuotation[];
}

export interface ProjectEventItem {
  id: number;
  project_id: number;
  actor_user_id?: number | null;
  type: string;
  payload: string;
  created_at: string;
}

export interface MyBidItem {
  quotation_id: number;
  quotation_code: string;
  project_id: number;
  project_code: string;
  project_title: string;
  currency: string;
  tender_status: string;
  submission_deadline?: string | null;
  extraction_status: string;
  total_quoted_amount: number;
  submitted_at: string;
  state: 'SUBMITTED' | 'UNDER_REVIEW' | 'AWARDED' | 'NOT_SELECTED' | string;
}

export interface ReviewQueueItem {
  id: string;
  reconciliation_id?: number | null;
  quotation_item_id?: number | null;
  kind: 'PENDING_MATCH' | 'UNMATCHED' | 'EXTRACTION_REVIEW' | string;
  reason: 'AMBIGUOUS' | 'LOW_CONFIDENCE' | 'UNMATCHED' | 'MISSING_FIELDS' | string;
  project: {
    id: number;
    title: string;
    code: string;
  };
  quotation: {
    id: number;
    vendor_name: string;
    currency: string;
  };
  vendor_line?: {
    description: string;
    unit: string;
    quantity: number;
    unit_price_minor: number;
  } | null;
  suggested_boq?: {
    id: number;
    code: string;
    description: string;
    unit: string;
    estimated_unit_price_minor: number;
  } | null;
  confidence?: number | null;
  price_diff_percent?: number | null;
  unavailable_fields?: string[];
  created_at: string;
}

export interface ReviewQueueSummary {
  total: number;
  by_kind: Record<string, number>;
  by_project: Record<string, number>;
}

export interface ReviewQueueActionResult {
  id: number;
  ok: boolean;
  error_code?: string;
  message?: string;
}

export interface ChatThread {
  project_id: number;
  project_code: string;
  project_title: string;
  contractor_id: number;
  peer_name: string;
  peer_role: string;
  last_message?: string;
  last_at?: string;
  unread_count?: number;
  is_archived?: boolean;
}

export interface ChatMessageItem {
  id: number;
  procurement_project_id: number;
  contractor_id: number;
  sender_id: number;
  sender_name: string;
  sender_role: string;
  body: string;
  created_at: string;
}
