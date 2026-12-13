export interface SessionUser {
  id: number;
  full_name: string;
  email: string;
  role: string;
  company_name?: string;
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
  master_boq_items: MasterBOQItem[];
  vendor_quotations: VendorQuotation[];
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
