# Error Docs
Every known error in the application, with help on how to solve each one.

## Getting help
If you run into an error that is not documented here, or you cannot solve it, feel free to open an issue or send an email to:
arthuroscarsoares@gmail.com

## Known errors
- [Invalid arguments](invalid_arguments.md)
- [Cannot reach the signaling server](server_unreachable.md)
- [ID already registered](id_already_registered.md)
- [Host not found](peer_not_found.md)
- [Host busy](host_busy.md)
- [Refused by the host](refused_by_host.md)
- [Host did not answer in time](confirmation_timeout.md)
- [Signaling server disconnected](server_disconnected.md)
- [Peer connection failed](peer_connection_failed.md)
- [Insecure server address](insecure_server_url.md)
- [Server certificate not trusted](untrusted_certificate.md)
- [Certificate does not match the server address](certificate_name_mismatch.md)
- [Invalid certificate file](invalid_ca_file.md)
- [Server certificate expired or not yet valid](certificate_expired.md)
- [Server certificate changed](server_certificate_changed.md)
- [Saved server certificate expired or for another address](server_certificate_not_valid.md)
- [Server certificate not trusted by the user](certificate_not_trusted_by_user.md)
- [Known servers file cannot be used](known_servers_file.md)
- [Invalid line in the known servers file](known_servers_invalid_entry.md)
- [Certificate or key missing](tls_flags_incomplete.md)
- [Encryption required on the network](tls_required.md)
- [Server cannot load the certificate](server_tls_files.md)
- [Automatic certificate used with --cert or --key](auto_cert_with_cert_flags.md)
- [Address for the automatic certificate missing](cert_host_required.md)
- [Invalid certificate address](invalid_cert_host.md)
- [Certificate address without automatic certificate](cert_host_without_auto_cert.md)
- [Automatic certificate files cannot be used](auto_certificate_files.md)
- [Safety code not confirmed](safety_code_not_confirmed.md)
- [Safety code commitment mismatch](safety_code_commitment_mismatch.md)
- [Safety code exchange failed](safety_code_handshake_failed.md)
- [Screen capture unavailable](screen_capture_unavailable.md)
- [Screen encoder failed](screen_encoder_failed.md)
- [Screen viewer unavailable](screen_viewer_unavailable.md)

## For agents
Document each error in its own `.md` file in this folder, and add a link to it in the list above. Each error must have:
- Title
- Description
- Cause
- Possible solution
- Date it was documented
