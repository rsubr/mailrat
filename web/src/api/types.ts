// Mirrors internal/desktop/types.go (no json tags, so Go field names).
export interface Account { ID: string; Email: string; PhotoURL: string; DisplayName: string }
export interface AccountSettings { AccountID: string; SyncPeriod: string }
export interface GlobalSettings { SyncFrequency: string; DefaultAccountID: string; ImageMode: 'off' | 'secure' | 'always' }
export interface MessageBody { html: string; held: number; action: '' | 'load'; junk: boolean }
export type ImageState = 'ok' | 'click' | 'blank' | 'insecure' | 'failed';
export interface SyncConfig { LabelID: string; LabelName: string; Mode: 'all' | 'days' | 'count'; Value: number }
export interface Thread {
  ID: string; AccountID: string; Subject: string; Participants: string; Snippet: string; Date: number;
  IsUnread: boolean; IsStarred: boolean; MessageCount: number; HasAttachments: boolean; LabelIDs: string[];
}
export interface Attachment { Name: string; MimeType: string; Size: number; AttachmentID: string }
export interface Message {
  ID: string; ThreadID: string; MessageID: string; AccountID: string; Subject: string;
  FromAddr: string; ToAddr: string; CcAddr: string; BccAddr: string; ReplyTo: string; References: string;
  InReplyTo: string; RecipientsKnown: boolean; Body: string; Snippet: string; Date: number; IsUnread: boolean;
  HasAttachments: boolean; Attachments: Attachment[] | null;
}
export interface Label { ID: string; Name: string; Type: string; TextColor: string; BackgroundColor: string }
export interface Contact { ID: string; AccountID: string; Name: string; Email: string; Phone: string; Count: number }
export interface APIErrorEntry { Timestamp: number; Message: string }
export interface Upload { UploadID: string; Filename: string; MIMEType: string; Size: number }
export interface Outbound {
  AccountID: string; To: string; Cc: string; Bcc: string; Subject: string; Body: string;
  InReplyTo: string; References: string; ThreadID: string; DraftID: string; Attachments: Upload[];
}
