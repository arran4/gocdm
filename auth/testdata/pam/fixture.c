/* Isolated test module. Never install this permissive fixture in a host PAM stack. */
#include <security/pam_appl.h>
#include <security/pam_modules.h>
#include <stdlib.h>
#include <string.h>

static int exchange(pam_handle_t *pamh, int style, const char *label,
                    const char *expected) {
    const void *item = NULL;
    int status = pam_get_item(pamh, PAM_CONV, &item);
    if (status != PAM_SUCCESS || item == NULL) return PAM_CONV_ERR;
    const struct pam_conv *conversation = item;
    struct pam_message message = {style, label};
    const struct pam_message *messages[] = {&message};
    struct pam_response *responses = NULL;
    status = conversation->conv(1, messages, &responses, conversation->appdata_ptr);
    if (status != PAM_SUCCESS) return status;
    if (expected != NULL && (responses == NULL || responses[0].resp == NULL ||
                             strcmp(responses[0].resp, expected) != 0)) {
        status = PAM_AUTH_ERR;
    }
    if (responses != NULL) {
        if (responses[0].resp != NULL) {
            volatile char *bytes = responses[0].resp;
            size_t length = strlen(responses[0].resp);
            while (length-- > 0) *bytes++ = 0;
            free(responses[0].resp);
        }
        free(responses);
    }
    return status;
}

static int wants_change(int argc, const char **argv) {
    for (int index = 0; index < argc; index++) {
        if (strcmp(argv[index], "change") == 0) return 1;
    }
    return 0;
}

PAM_EXTERN int pam_sm_authenticate(pam_handle_t *pamh, int flags,
                                  int argc, const char **argv) {
    (void)flags; (void)argc; (void)argv;
    int status = exchange(pamh, PAM_TEXT_INFO, "Native fixture banner", NULL);
    if (status != PAM_SUCCESS) return status;
    status = exchange(pamh, PAM_PROMPT_ECHO_ON, "Account identifier: ", "fixture-user");
    if (status != PAM_SUCCESS) return status;
    status = exchange(pamh, PAM_PROMPT_ECHO_OFF, "Primary secret: ", "fixture-password");
    if (status != PAM_SUCCESS) return status;
    status = exchange(pamh, PAM_PROMPT_ECHO_ON, "Token label: ", "hardware-token");
    if (status != PAM_SUCCESS) return status;
    status = exchange(pamh, PAM_PROMPT_ECHO_OFF, "Verification code: ", "654321");
    if (status != PAM_SUCCESS) return status;
    return pam_set_item(pamh, PAM_USER, "fixture-user");
}

PAM_EXTERN int pam_sm_acct_mgmt(pam_handle_t *pamh, int flags,
                               int argc, const char **argv) {
    (void)flags;
    for (int index = 0; index < argc; index++) {
        if (strcmp(argv[index], "expired") == 0) return PAM_ACCT_EXPIRED;
    }
    if (wants_change(argc, argv) && pam_getenv(pamh, "GOCDM_FIXTURE_CHANGED") == NULL)
        return PAM_NEW_AUTHTOK_REQD;
    return PAM_SUCCESS;
}

PAM_EXTERN int pam_sm_chauthtok(pam_handle_t *pamh, int flags,
                               int argc, const char **argv) {
    (void)argc; (void)argv;
    if (flags & PAM_PRELIM_CHECK)
        return exchange(pamh, PAM_PROMPT_ECHO_OFF, "Current token for update: ",
                        "fixture-current-token");
    if (flags & PAM_UPDATE_AUTHTOK) {
        int status = exchange(pamh, PAM_PROMPT_ECHO_OFF, "New token: ",
                              "fixture-new-token");
        if (status != PAM_SUCCESS) return status;
        status = exchange(pamh, PAM_PROMPT_ECHO_OFF, "Confirm new token: ",
                          "fixture-new-token");
        if (status != PAM_SUCCESS) return status;
        return pam_putenv(pamh, "GOCDM_FIXTURE_CHANGED=1");
    }
    return PAM_SYSTEM_ERR;
}

PAM_EXTERN int pam_sm_setcred(pam_handle_t *pamh, int flags,
                             int argc, const char **argv) {
    (void)argc; (void)argv;
    if (flags & PAM_DELETE_CRED) return pam_putenv(pamh, "GOCDM_FIXTURE_CRED=deleted");
    return pam_putenv(pamh, "GOCDM_FIXTURE_CRED=established");
}

PAM_EXTERN int pam_sm_open_session(pam_handle_t *pamh, int flags,
                                  int argc, const char **argv) {
    (void)flags; (void)argc; (void)argv;
    int status = exchange(pamh, PAM_TEXT_INFO, "Native session notice", NULL);
    if (status != PAM_SUCCESS) return status;
    return pam_putenv(pamh, "GOCDM_FIXTURE_OPEN=1");
}

PAM_EXTERN int pam_sm_close_session(pam_handle_t *pamh, int flags,
                                   int argc, const char **argv) {
    (void)flags; (void)argc; (void)argv;
    return exchange(pamh, PAM_TEXT_INFO, "Native logout notice", NULL);
}
