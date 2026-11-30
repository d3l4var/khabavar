// KHABAVAR admin panel — articleStatus.
//
// Lifted verbatim out of main.tsx (C.2 prep): one screen per file, so the remaining
// panel screens do not grow a 1300-line module.
import {
  ArticleAction,
} from '../../../shared/api'

export const ARTICLE_STATUSES = ['DRAFT', 'IN_REVIEW', 'APPROVED', 'SCHEDULED', 'PUBLISHED', 'UNPUBLISHED', 'ARCHIVED'] as const

export const TRANSITIONS: Record<string, ArticleAction[]> = {
  DRAFT: ['submit'],
  IN_REVIEW: ['approve', 'reject'],
  APPROVED: ['schedule', 'publish', 'reject'],
  SCHEDULED: ['publish'],
  PUBLISHED: ['unpublish', 'archive'],
  UNPUBLISHED: ['publish', 'archive'],
  ARCHIVED: [],
}

export const ACTION_LABEL: Record<ArticleAction, string> = {
  submit: 'ارسال به بازبینی',
  review: 'بازبینی',
  approve: 'تأیید',
  schedule: 'زمان‌بندی',
  publish: 'انتشار',
  unpublish: 'لغو انتشار',
  archive: 'بایگانی',
  reject: 'رد',
}

export function statusTone(status: string) {
  if (status === 'PUBLISHED') return 'success' as const
  if (status === 'ARCHIVED' || status === 'IN_REVIEW' || status === 'UNPUBLISHED') return 'neutral' as const
  if (status === 'DRAFT') return 'warning' as const
  return 'neutral' as const
}
