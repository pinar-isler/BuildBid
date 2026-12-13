import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { NotificationBell } from '@/components/NotificationBell';
import type { NotificationItem } from '@/lib/types';

const sampleNotifications: NotificationItem[] = [
  {
    id: 1,
    project_id: 10,
    title: 'New Quotation Uploaded',
    body: 'Alpha Co uploaded a quotation',
    is_read: false,
    link: '/workspace/10',
  },
  {
    id: 2,
    project_id: 10,
    title: 'Earlier Alert',
    body: 'Already read alert',
    is_read: true,
  },
];

describe('NotificationBell', () => {
  it('renders unread badge and triggers markRead, markAllRead, and navigate', () => {
    const onToggle = vi.fn();
    const onMarkRead = vi.fn();
    const onMarkAllRead = vi.fn();
    const onNavigate = vi.fn();

    render(
      <NotificationBell
        notifications={sampleNotifications}
        unreadCount={1}
        open
        onToggle={onToggle}
        onMarkRead={onMarkRead}
        onMarkAllRead={onMarkAllRead}
        onNavigate={onNavigate}
      />
    );

    expect(screen.getByText('1')).toBeInTheDocument();
    expect(screen.getByText('New Quotation Uploaded')).toBeInTheDocument();

    fireEvent.click(screen.getByText('Mark read'));
    expect(onMarkRead).toHaveBeenCalledWith(1);

    fireEvent.click(screen.getByText('Mark all read'));
    expect(onMarkAllRead).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getAllByText('Open tender')[0]);
    expect(onNavigate).toHaveBeenCalledWith('/workspace/10');
  });
});
