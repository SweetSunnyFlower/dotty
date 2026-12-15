import { useEffect } from 'react';
import { usePage } from '@inertiajs/react';
import { toast } from 'sonner';

/** Displays one-time Inertia flash messages using the shared toast renderer. */
export function FlashToaster() {
    const flash = usePage().flash;

    useEffect(() => {
        if (!flash) return;
        if (typeof flash.toast === 'string' && flash.toast) toast.success(flash.toast);
        else if (typeof flash.status === 'string' && flash.status) toast.success(flash.status);
        if (typeof flash.error === 'string' && flash.error) toast.error(flash.error);
    }, [flash]);

    return null;
}
