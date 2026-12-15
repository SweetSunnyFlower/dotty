import { Head } from '@inertiajs/react';
import { OfficeScreen } from '@/components/office/office-screen';
import type { OfficeSnapshot } from '@/lib/office/types';

export default function Office({ snapshot }: { snapshot: OfficeSnapshot }) {
    return (
        <>
            <Head title="办公室" />
            <OfficeScreen snapshot={snapshot} />
        </>
    );
}
