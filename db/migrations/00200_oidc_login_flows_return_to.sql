-- +goose Up
-- §16.1: a login flow keeps the portal page that asked for sign-in, so the
-- callback can return the browser there instead of to the start address.
-- Control stores only a path on the portal's own origin and checks it again
-- before it redirects; the constraint refuses anything that is not one.
-- chr(92) is a backslash, which some browsers read as a slash. The length
-- bounds are two comparisons, not BETWEEN, so a dump restores the same
-- constraint text.
ALTER TABLE oidc_login_flows
 ADD COLUMN return_to TEXT CHECK (
  return_to IS NULL OR (
   length(return_to) >= 1
   AND length(return_to) <= 2048
   AND left(return_to, 1) = '/'
   AND left(return_to, 2) <> '//'
   AND strpos(return_to, chr(92)) = 0
  )
 );

-- +goose Down
ALTER TABLE oidc_login_flows
 DROP COLUMN return_to;
