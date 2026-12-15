import { useEffect, useRef } from 'react';

export default function TextInput({ type = 'text', className = '', isFocused = false, ref, ...props }) {
    const local = useRef(null);
    const input = ref ?? local;

    useEffect(() => {
        if (isFocused) input.current?.focus();
    }, [isFocused, input]);

    return (
        <input
            {...props}
            type={type}
            ref={input}
            className={'border-gray-300 dark:border-gray-700 dark:bg-gray-900 dark:text-gray-300 focus:border-indigo-500 dark:focus:border-indigo-600 focus:ring-indigo-500 dark:focus:ring-indigo-600 rounded-md shadow-sm ' + className}
        />
    );
}
