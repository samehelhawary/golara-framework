import { createContext, useContext, useState } from 'react';
import { Link } from '@golara/bridge-react';

const DropdownContext = createContext({ open: false, setOpen: () => {} });

/** A menu that opens under its trigger: <Dropdown><Dropdown.Trigger/><Dropdown.Content/></Dropdown>. */
export default function Dropdown({ children }) {
    const [open, setOpen] = useState(false);
    return (
        <DropdownContext.Provider value={{ open, setOpen }}>
            <div className="relative">{children}</div>
        </DropdownContext.Provider>
    );
}

function Trigger({ children }) {
    const { open, setOpen } = useContext(DropdownContext);
    return (
        <>
            <div onClick={() => setOpen(!open)}>{children}</div>
            {open && <div className="fixed inset-0 z-40" onClick={() => setOpen(false)} />}
        </>
    );
}

function Content({ align = 'right', width = 'w-48', contentClasses = 'py-1 bg-white dark:bg-gray-700', children }) {
    const { open, setOpen } = useContext(DropdownContext);
    if (!open) return null;
    const alignment = align === 'left' ? 'origin-top-left start-0' : 'origin-top-right end-0';
    return (
        <div className={'absolute z-50 mt-2 rounded-md shadow-lg ' + alignment + ' ' + width} onClick={() => setOpen(false)}>
            <div className={'rounded-md ring-1 ring-black/5 ' + contentClasses}>{children}</div>
        </div>
    );
}

function DropdownLink({ className = '', children, ...props }) {
    return (
        <Link
            {...props}
            className={'block w-full px-4 py-2 text-start text-sm leading-5 text-gray-700 dark:text-gray-300 hover:bg-gray-100 dark:hover:bg-gray-800 focus:outline-none focus:bg-gray-100 dark:focus:bg-gray-800 transition duration-150 ease-in-out ' + className}
        >
            {children}
        </Link>
    );
}

Dropdown.Trigger = Trigger;
Dropdown.Content = Content;
Dropdown.Link = DropdownLink;
