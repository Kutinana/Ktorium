use std::cell::RefCell;
use std::{ptr, slice};

use crate::Session;

thread_local! {
    static SESSION: RefCell<Session> = RefCell::new(Session::default());
}

/// Allocates a request buffer of exactly `len` bytes in the module's memory.
#[unsafe(no_mangle)]
pub extern "C" fn alloc(len: u32) -> *mut u8 {
    Box::into_raw(vec![0u8; len as usize].into_boxed_slice()).cast()
}

/// Frees a request or reply buffer using the same length it was allocated with.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn dealloc(buffer: *mut u8, len: u32) {
    // The caller must pass a live buffer from alloc or preview.
    drop(unsafe { Box::from_raw(ptr::slice_from_raw_parts_mut(buffer, len as usize)) });
}

/// Reads a request from an allocated buffer and returns a new reply buffer.
/// The high 32 bits contain the reply pointer and the low 32 bits its length.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn preview(request: *const u8, len: u32) -> u64 {
    // The caller must keep the allocated request buffer live for this call.
    let line = unsafe { slice::from_raw_parts(request, len as usize) };
    let reply = SESSION
        .with(|session| session.borrow_mut().reply_line(line))
        .into_bytes()
        .into_boxed_slice();
    let len = reply.len() as u32;
    let buffer = Box::into_raw(reply).cast::<u8>();
    (buffer as u64) << 32 | u64::from(len)
}
